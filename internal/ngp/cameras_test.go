package ngp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"google.golang.org/grpc"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func TestAdapterListCamerasFollowsPageToken(t *testing.T) {
	c, s, ctx := startAdapterFake(t, fixtureWithCameraCount(t, 78), fakengp.Options{})

	cameras, err := c.ListCameras(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) != 78 {
		t.Errorf("cameras = %d, ожидали 78", len(cameras))
	}
	if got := s.Calls()[domainpb.DomainService_ListCameras_FullMethodName]; got != 8 {
		t.Errorf("ListCameras вызван %d раз, ожидали 8", got)
	}
	first := cameras[0]
	if first.AccessPoint == "" || first.DeviceID == "" || first.DisplayName == "" || len(first.GroupIDs) == 0 {
		t.Errorf("не заполнены поля первой камеры: %+v", first)
	}
}

func TestAdapterListCamerasReadsActivated(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{}, grpc.WithChainStreamInterceptor(
		func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			stream, err := streamer(ctx, desc, cc, method, opts...)
			return &mutatingClientStream{ClientStream: stream, mutate: func(msg any) {
				resp := msg.(*domainpb.ListCamerasResponse)
				for _, camera := range resp.Items {
					camera.IsActivated = true
				}
			}}, err
		}))

	cameras, err := c.ListCameras(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) == 0 || !cameras[0].Activated {
		t.Errorf("первая камера Activated = false, ожидали true из is_activated")
	}
}

func TestAdapterListCamerasFullLastPage(t *testing.T) {
	c, s, ctx := startAdapterFake(t, fixtureWithCameraCount(t, 80), fakengp.Options{})

	cameras, err := c.ListCameras(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) != 80 {
		t.Errorf("cameras = %d, ожидали 80", len(cameras))
	}
	if got := s.Calls()[domainpb.DomainService_ListCameras_FullMethodName]; got != 9 {
		t.Errorf("ListCameras вызван %d раз, ожидали 8 полных страниц и пустой конец", got)
	}
}

func TestAdapterListCamerasStopsOnBadToken(t *testing.T) {
	c, s, ctx := startAdapterFake(t, fixtureWithCameraCount(t, 78), fakengp.Options{}, grpc.WithChainStreamInterceptor(
		func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			stream, err := streamer(ctx, desc, cc, method, opts...)
			return &mutatingClientStream{ClientStream: stream, mutate: func(msg any) {
				resp := msg.(*domainpb.ListCamerasResponse)
				if resp.NextPageToken != "" {
					resp.NextPageToken = "bad-token"
				}
			}}, err
		}))

	_, err := c.ListCameras(ctx, 10)
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %T %v, ожидали *problem.Problem", err, err)
	}
	if p.Status != 502 || p.Code != problem.CodeUpstreamUnavailable {
		t.Errorf("Problem = %+v, ожидали 502 UPSTREAM_UNAVAILABLE", p)
	}
	if got := s.Calls()[domainpb.DomainService_ListCameras_FullMethodName]; got != 2 {
		t.Errorf("ListCameras вызван %d раз, ожидали останов после отказа второй страницы", got)
	}
}

func TestAdapterListCamerasDeduplicatesAccessPoint(t *testing.T) {
	c, _, ctx := startAdapterFake(t, fixtureWithCameraCount(t, 78), fakengp.Options{}, grpc.WithChainStreamInterceptor(
		func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			stream, err := streamer(ctx, desc, cc, method, opts...)
			return &mutatingClientStream{ClientStream: stream, mutate: func(msg any) {
				resp := msg.(*domainpb.ListCamerasResponse)
				if len(resp.Items) > 0 {
					resp.Items = append([]*domainpb.Camera{resp.Items[0]}, resp.Items...)
				}
			}}, err
		}))

	cameras, err := c.ListCameras(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) != 78 {
		t.Errorf("cameras = %d, ожидали 78 без повторов", len(cameras))
	}
	seen := make(map[string]bool, len(cameras))
	for _, camera := range cameras {
		if seen[camera.AccessPoint] {
			t.Errorf("повтор AccessPoint %q", camera.AccessPoint)
		}
		seen[camera.AccessPoint] = true
	}
}

func TestAdapterListCamerasRejectsLoopedToken(t *testing.T) {
	repeatedToken := ""
	c, s, ctx := startAdapterFake(t, fixtureWithCameraCount(t, 78), fakengp.Options{}, grpc.WithChainStreamInterceptor(
		func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			stream, err := streamer(ctx, desc, cc, method, opts...)
			return &mutatingClientStream{ClientStream: stream, mutate: func(msg any) {
				resp := msg.(*domainpb.ListCamerasResponse)
				if repeatedToken == "" {
					repeatedToken = resp.NextPageToken
				}
				resp.NextPageToken = repeatedToken
			}}, err
		}))

	_, err := c.ListCameras(ctx, 10)
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %T %v, ожидали *problem.Problem", err, err)
	}
	if got := s.Calls()[domainpb.DomainService_ListCameras_FullMethodName]; got != 10000 {
		t.Errorf("ListCameras вызван %d раз, ожидали предел 10000", got)
	}
}

func TestAdapterListGroups(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	groups, err := c.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 32 {
		t.Fatalf("groups = %d, ожидали 31 папку и Default", len(groups))
	}
	const defaultID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"
	var root, folder bool
	for _, group := range groups {
		if group.UID == defaultID {
			root = group.Name != "" && group.ParentID == ""
		}
		if group.UID == "40000001-0000-4000-8000-000000000000" {
			folder = group.Name != "" && group.ParentID == defaultID
		}
	}
	if !root || !folder {
		t.Errorf("Default или известная папка не преобразованы: root = %v, folder = %v", root, folder)
	}
}

type mutatingClientStream struct {
	grpc.ClientStream
	mutate func(any)
}

func (s *mutatingClientStream) RecvMsg(msg any) error {
	if err := s.ClientStream.RecvMsg(msg); err != nil {
		return err
	}
	s.mutate(msg)
	return nil
}

func fixtureWithCameraCount(t *testing.T, count int) []byte {
	t.Helper()
	var doc struct {
		Units []map[string]any `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &doc); err != nil {
		t.Fatal(err)
	}
	var template map[string]any
	cameras := 0
	for _, unit := range doc.Units {
		if unit["kind"] == "camera" {
			cameras++
			if template == nil {
				template = unit
			}
		}
	}
	if template == nil || cameras > count {
		t.Fatalf("в наборе %d камер, нельзя получить %d", cameras, count)
	}
	for i := cameras; i < count; i++ {
		raw, err := json.Marshal(template)
		if err != nil {
			t.Fatal(err)
		}
		var clone map[string]any
		if err := json.Unmarshal(raw, &clone); err != nil {
			t.Fatal(err)
		}
		clone["uid"] = fmt.Sprintf("adapter-camera-%03d", i+1)
		clone["name"] = fmt.Sprintf("Камера адаптера %03d", i+1)
		properties := clone["properties"].(map[string]any)
		properties["identifier"] = fmt.Sprintf("adapter-%03d", i+1)
		doc.Units = append(doc.Units, clone)
	}
	patch, err := json.Marshal(map[string]any{"units": doc.Units})
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

func TestAdapterGetCamerasByComponents(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	cameras, err := c.ListCameras(ctx, 1000)
	if err != nil || len(cameras[0].Streams) == 0 {
		t.Fatalf("камеры: %d, %v", len(cameras), err)
	}
	found, notFound, unreachable, err := c.GetCamerasByComponents(ctx, []string{cameras[0].Streams[0].AccessPoint})
	if err != nil || len(found) != 1 || len(notFound) != 0 || len(unreachable) != 0 {
		t.Fatalf("GetCamerasByComponents: %d, %v, %v, %v", len(found), notFound, unreachable, err)
	}
	if found[0].AccessPoint != cameras[0].AccessPoint {
		t.Fatalf("камера %q, ожидали %q", found[0].AccessPoint, cameras[0].AccessPoint)
	}
}

func TestAdapterListCamerasByGroups(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	cameras, err := c.ListCameras(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	group := ""
	for _, camera := range cameras {
		for _, candidate := range camera.GroupIDs {
			if candidate != "e2f20843-7ce5-d04c-8a4f-826e8b16d39c" {
				group = candidate
				break
			}
		}
	}
	if group == "" {
		t.Fatal("в наборе нет нестандартной папки")
	}
	found, err := c.ListCamerasByGroups(ctx, []string{group}, 1000)
	if err != nil || len(found) == 0 {
		t.Fatalf("ListCamerasByGroups: %d, %v", len(found), err)
	}
	for _, camera := range found {
		if !slices.Contains(camera.GroupIDs, group) {
			t.Fatalf("камера %q не входит в группу %q", camera.AccessPoint, group)
		}
	}
}
