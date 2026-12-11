package fakengp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

type replicaState struct {
	mu       sync.Mutex
	enabled  atomic.Bool
	follower atomic.Bool
	peer     string
	delay    time.Duration
	primary  bool
	sequence uint64
	applied  uint64
	client   *http.Client
}

func newReplicaState() *replicaState {
	return &replicaState{client: &http.Client{}}
}

// UNVERIFIED: /control/replicas соединяет два экземпляра стенда; primary задаёт единственную точку фиксации.
func (s *Server) controlReplicas(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Peer    string `json:"peer"`
		DelayMS int    `json:"delayMs"`
		Primary bool   `json:"primary"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.DelayMS < 0 || body.DelayMS > 60000 {
		http.Error(w, "некорректные peer или delayMs", http.StatusBadRequest)
		return
	}
	if body.Peer != "" {
		parsed, err := url.Parse(body.Peer)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			http.Error(w, "peer должен быть HTTP-адресом", http.StatusBadRequest)
			return
		}
	}
	s.SetReplica(body.Peer, time.Duration(body.DelayMS)*time.Millisecond, body.Primary)
	w.WriteHeader(http.StatusNoContent)
}

// SetReplica задаёт HTTP-адрес соседа, задержку доставки и роль узла в поддельном домене.
func (s *Server) SetReplica(peer string, delay time.Duration, primary bool) {
	s.replica.mu.Lock()
	defer s.replica.mu.Unlock()
	s.replica.peer = peer
	s.replica.delay = delay
	s.replica.primary = primary
	s.replica.sequence = 0
	s.replica.applied = 0
	s.replica.follower.Store(peer != "" && !primary)
	s.replica.enabled.Store(peer != "")
}

func (s *Server) replicaWriteTarget() (string, *http.Client, bool) {
	s.replica.mu.Lock()
	defer s.replica.mu.Unlock()
	return s.replica.peer, s.replica.client, s.replica.peer != "" && !s.replica.primary
}

// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:383-399 и
// ../ngp.axxon/CIS/InfraServer/SharedDBOperations.cpp:233-244 —
// CAS проверяется по общему снимку фиксации, а не по отстающему снимку чтения реплики.
func (s *Server) forwardChangeConfig(ctx context.Context, req *configpb.ChangeConfigRequest) (bool, *configpb.ChangeConfigResponse, error) {
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false, nil, nil
	}
	resp := &configpb.ChangeConfigResponse{}
	return true, resp, replicaRPC(ctx, client, peer+"/control/internal/change-config", req, resp)
}

func (s *Server) forwardKVCommit(ctx context.Context, req *configpb.SharedKVCommitRequest) (bool, *configpb.SharedKVCommitResponse, error) {
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false, nil, nil
	}
	resp := &configpb.SharedKVCommitResponse{}
	return true, resp, replicaRPC(ctx, client, peer+"/control/internal/shared-kv-commit", req, resp)
}

func (s *Server) forwardMembership(ctx context.Context, req *groupspb.SetObjectsMembershipRequest) (bool, *groupspb.SetObjectsMembershipResponse, error) {
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false, nil, nil
	}
	resp := &groupspb.SetObjectsMembershipResponse{}
	return true, resp, replicaRPC(ctx, client, peer+"/control/internal/membership", req, resp)
}

func (s *Server) forwardChangeGroups(ctx context.Context, req *groupspb.ChangeGroupsRequest) (bool, *emptypb.Empty, error) {
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false, nil, nil
	}
	resp := &emptypb.Empty{}
	return true, resp, replicaRPC(ctx, client, peer+"/control/internal/change-groups", req, resp)
}

func replicaRPC(ctx context.Context, client *http.Client, endpoint string, req, resp proto.Message) error {
	raw, err := protojson.Marshal(req)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2481-2568 — клиентский deadline не отменяет уже принятую запись.
	httpReq, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		if values := md.Get(authTokenName); len(values) == 1 {
			httpReq.Header.Set("x-fakengp-auth-token", values[0])
		}
		if values := md.Get("x-fakengp-role-ids"); len(values) > 0 {
			httpReq.Header.Set("x-fakengp-role-ids", strings.Join(values, ","))
		}
	}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return status.Error(codes.Unavailable, err.Error())
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		return status.Errorf(codes.Unavailable, "первичная реплика ответила %s", httpResp.Status)
	}
	raw, err = io.ReadAll(io.LimitReader(httpResp.Body, 16<<20))
	if err != nil {
		return status.Error(codes.Unavailable, err.Error())
	}
	if err := protojson.Unmarshal(raw, resp); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	return nil
}

func (s *Server) controlInternalChangeConfig(w http.ResponseWriter, r *http.Request) {
	req := &configpb.ChangeConfigRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	resp, err := s.changeConfigLocal(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.scheduleReplicaSync()
	writeReplicaRPC(w, resp)
}

func (s *Server) controlInternalKVCommit(w http.ResponseWriter, r *http.Request) {
	req := &configpb.SharedKVCommitRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	resp, err := s.commitLocal(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.scheduleReplicaSync()
	writeReplicaRPC(w, resp)
}

func (s *Server) controlInternalMembership(w http.ResponseWriter, r *http.Request) {
	req := &groupspb.SetObjectsMembershipRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	resp := s.setMembershipLocal(req)
	s.scheduleReplicaSync()
	writeReplicaRPC(w, resp)
}

func (s *Server) controlInternalChangeGroups(w http.ResponseWriter, r *http.Request) {
	req := &groupspb.ChangeGroupsRequest{}
	if !decodeReplicaRPC(w, r, req) {
		return
	}
	resp, err := s.changeGroupsLocal(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.scheduleReplicaSync()
	writeReplicaRPC(w, resp)
}

func decodeReplicaRPC(w http.ResponseWriter, r *http.Request, message proto.Message) bool {
	return decodeReplicaRPCWithLimit(w, r, message, 16<<20)
}

func decodeReplicaRPCWithLimit(w http.ResponseWriter, r *http.Request, message proto.Message, limit int64) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err == nil {
		err = protojson.Unmarshal(raw, message)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeReplicaRPC(w http.ResponseWriter, message proto.Message) {
	raw, err := protojson.Marshal(message)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

type replicaSnapshot struct {
	Sequence uint64               `json:"sequence"`
	Store    replicaStore         `json:"store"`
	Security *securitySnapshot    `json:"security"`
	KV       map[string]replicaKV `json:"kv"`
	KVSeq    uint64               `json:"kvSeq"`
}

type replicaKV struct {
	Revision string `json:"revision"`
	Value    []byte `json:"value"`
}

type replicaStore struct {
	Users    []User `json:"users"`
	Timezone string `json:"timezone"`
	// PasswordPolicy — политика набора: реплика сбрасывает безопасность по ней так же, как primary.
	PasswordPolicy    *FixturePasswordPolicy `json:"passwordPolicy,omitempty"`
	MeUserID          string                 `json:"meUserID"`
	Domain            string                 `json:"domain"`
	DomainDisplayName string                 `json:"domainDisplayName"`
	Units             []Unit                 `json:"units"`
	ByUID             map[string]Unit        `json:"byUID"`
	ByServer          map[string][]Unit      `json:"byServer"`
	Folders           []Folder               `json:"folders"`
	Memberships       []Membership           `json:"memberships"`
	Cameras           []Camera               `json:"cameras"`
	Storages          []Storage              `json:"storages"`
	Volumes           []Volume               `json:"volumes"`
	Bindings          []Binding              `json:"bindings"`
	Detectors         []Detector             `json:"detectors"`
	FreeNodes         []Unit                 `json:"freeNodes"`
	Hidden            map[string]bool        `json:"hidden"`
	Stand             StandState             `json:"stand"`
	Channels          int                    `json:"channels"`
	Revision          uint64                 `json:"revision"`
	DetectorSeq       uint64                 `json:"detectorSeq"`
	SharedETags       map[string]string      `json:"sharedETags"`
	Files             []FoundFile            `json:"files"`
	PosDevices        []PosDevice            `json:"posDevices"`
}

func snapshotStore(st *Store) replicaStore {
	if st == nil {
		return replicaStore{}
	}
	return replicaStore{
		Users: st.Users, Timezone: st.Timezone, PasswordPolicy: st.PasswordPolicy, MeUserID: st.MeUserID, Domain: st.Domain, DomainDisplayName: st.DomainDisplayName,
		Units: st.Units, ByUID: st.byUID, ByServer: st.byServer, Folders: st.Folders,
		Memberships: st.Memberships, Cameras: st.Cameras, Storages: st.Storages, Volumes: st.Volumes,
		Bindings: st.Bindings, Detectors: st.Detectors, FreeNodes: st.FreeNodes, Hidden: st.Hidden,
		Stand: st.Stand, Channels: st.channels, Revision: st.revision, DetectorSeq: st.detectorSeq,
		SharedETags: st.sharedETags, Files: st.Files, PosDevices: st.PosDevices,
	}
}

func (snapshot replicaStore) store() *Store {
	if snapshot.ByUID == nil {
		return nil
	}
	return &Store{
		Users: snapshot.Users, Timezone: snapshot.Timezone, PasswordPolicy: snapshot.PasswordPolicy, MeUserID: snapshot.MeUserID, Domain: snapshot.Domain, DomainDisplayName: snapshot.DomainDisplayName,
		Units: snapshot.Units, byUID: snapshot.ByUID, byServer: snapshot.ByServer, Folders: snapshot.Folders,
		Memberships: snapshot.Memberships, Cameras: snapshot.Cameras, Storages: snapshot.Storages, Volumes: snapshot.Volumes,
		Bindings: snapshot.Bindings, Detectors: snapshot.Detectors, FreeNodes: snapshot.FreeNodes, Hidden: snapshot.Hidden,
		Stand: snapshot.Stand, channels: snapshot.Channels, revision: snapshot.Revision, detectorSeq: snapshot.DetectorSeq,
		sharedETags: snapshot.SharedETags, Files: snapshot.Files, PosDevices: snapshot.PosDevices,
	}
}

// UNVERIFIED: фактическая задержка Hg не моделируется; стенд применяет снимок соседа через заданный delayMs (П12-3, П12-4).
func (s *Server) scheduleReplicaSync() {
	s.replica.mu.Lock()
	if !s.replica.primary || s.replica.peer == "" {
		s.replica.mu.Unlock()
		return
	}
	s.replica.sequence++
	sequence := s.replica.sequence
	peer := s.replica.peer
	delay := s.replica.delay
	client := s.replica.client
	s.replica.mu.Unlock()

	s.mu.Lock()
	snapshot := replicaSnapshot{Sequence: sequence, Store: snapshotStore(s.store), Security: snapshotSecurity(s.security), KV: map[string]replicaKV{}, KVSeq: s.kvSeq}
	for key, entry := range s.kv {
		snapshot.KV[key] = replicaKV{Revision: entry.revision, Value: bytes.Clone(entry.value)}
	}
	raw, err := json.Marshal(snapshot)
	s.mu.Unlock()
	if err != nil {
		slog.Error("fakengp: не удалось собрать снимок реплики", "error", err)
		return
	}
	time.AfterFunc(delay, func() {
		req, err := http.NewRequest(http.MethodPost, peer+"/control/internal/replica-snapshot", bytes.NewReader(raw))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			slog.Warn("fakengp: реплика недоступна", "error", err)
			return
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			slog.Warn("fakengp: реплика отклонила снимок", "status", resp.Status)
		}
	})
}

func (s *Server) controlReplicaSnapshot(w http.ResponseWriter, r *http.Request) {
	var snapshot replicaSnapshot
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&snapshot); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.replica.mu.Lock()
	if snapshot.Sequence <= s.replica.applied {
		s.replica.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.replica.applied = snapshot.Sequence
	s.mu.Lock()
	oldKV := s.kv
	oldStore := s.store
	oldSecurity := securityDigest(s.security)
	oldPasswords := securityPasswordDigest(s.security)
	s.store = snapshot.Store.store()
	s.security = snapshot.Security.state()
	s.syncLegacyUsersLocked()
	s.kv = make(map[string]sharedKVEntry, len(snapshot.KV))
	for key, entry := range snapshot.KV {
		s.kv[key] = sharedKVEntry{revision: entry.Revision, value: bytes.Clone(entry.Value)}
	}
	s.kvSeq = snapshot.KVSeq
	events := sharedKVDiffEvents(oldKV, s.kv)
	events = append(events, groupDiffEvents(oldStore, s.store)...)
	if oldSecurity != securityDigest(s.security) {
		events = append(events, newSharedConfigChangedEvent(securityPacket, eventspb.SharedConfigChangedEvent_CHANGED, s.store.nextETag(securityPacket)))
	}
	if oldPasswords != securityPasswordDigest(s.security) {
		events = append(events, newSharedConfigChangedEvent(passwordPacket, eventspb.SharedConfigChangedEvent_CHANGED, s.store.nextETag(passwordPacket)))
	}
	s.mu.Unlock()
	s.replica.mu.Unlock()
	// NGP: ../ngp.axxon/BL/NativeBL/DomainNotificationService.cpp:38-68 — SharedConfigChangedEvent локален для реплики.
	for _, event := range events {
		s.PublishEvent(event)
	}
	w.WriteHeader(http.StatusNoContent)
}

func sharedKVDiffEvents(old, current map[string]sharedKVEntry) []*eventspb.Event {
	keys := map[string]bool{}
	for key := range old {
		keys[key] = true
	}
	for key := range current {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	var events []*eventspb.Event
	for _, key := range ordered {
		before, existed := old[key]
		after, exists := current[key]
		switch {
		case !existed && exists:
			events = append(events, newSharedConfigChangedEvent(key, eventspb.SharedConfigChangedEvent_ADDED, after.revision))
		case existed && !exists:
			events = append(events, newSharedConfigChangedEvent(key, eventspb.SharedConfigChangedEvent_REMOVED, before.revision))
		case existed && exists && before.revision != after.revision:
			events = append(events, newSharedConfigChangedEvent(key, eventspb.SharedConfigChangedEvent_CHANGED, after.revision))
		}
	}
	return events
}
