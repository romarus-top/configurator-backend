package fakengp

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Unit — объект набора. uid хранится как есть (ADR-015).
type Unit struct {
	UID, Kind, Name string
	Props           map[string]any
}

// Store — данные поддельного NGP, разобранные из набора.
type Store struct {
	Users    []User
	Timezone string
	MeUserID string
	Domain   string // имя домена из набора

	Units    []Unit
	byUID    map[string]Unit
	byServer map[string][]Unit // камеры по uid сервера
}

type fixtureFile struct {
	Timezone string `json:"timezone"`
	Units    []struct {
		UID        string         `json:"uid"`
		Kind       string         `json:"kind"`
		Name       string         `json:"name"`
		Properties map[string]any `json:"properties"`
	} `json:"units"`
	Access struct {
		Users []struct {
			ID      string `json:"id"`
			Login   string `json:"login"`
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"users"`
	} `json:"access"`
	Me struct {
		UserID string `json:"userId"`
	} `json:"me"`
}

// LoadFixture применяет JSON Merge Patch (RFC 7396) к набору и разбирает результат.
// Пустой patch — без наложения.
func LoadFixture(fixture, patch []byte) (*Store, error) {
	var doc any
	if err := json.Unmarshal(fixture, &doc); err != nil {
		return nil, fmt.Errorf("набор: %w", err)
	}
	if len(bytes.TrimSpace(patch)) > 0 {
		var p any
		if err := json.Unmarshal(patch, &p); err != nil {
			return nil, fmt.Errorf("патч: %w", err)
		}
		doc = mergePatch(doc, p)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var f fixtureFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("набор после патча: %w", err)
	}
	st := &Store{
		Timezone: f.Timezone,
		MeUserID: f.Me.UserID,
		byUID:    map[string]Unit{},
		byServer: map[string][]Unit{},
	}
	for _, u := range f.Access.Users {
		st.Users = append(st.Users, User{ID: u.ID, Login: u.Login, Name: u.Name, Enabled: u.Enabled})
	}
	for _, u := range f.Units {
		unit := Unit{UID: u.UID, Kind: u.Kind, Name: u.Name, Props: u.Properties}
		st.Units = append(st.Units, unit)
		st.byUID[u.UID] = unit
		if u.Kind == "domain" && st.Domain == "" {
			st.Domain = u.Name
		}
	}
	for _, u := range st.Units {
		if u.Kind == "camera" {
			if sid, _ := u.Props["serverId"].(string); sid != "" {
				st.byServer[sid] = append(st.byServer[sid], u)
			}
		}
	}
	return st, nil
}

// CountByKind — число объектов набора по видам.
func (st *Store) CountByKind() map[string]int {
	c := map[string]int{}
	for _, u := range st.Units {
		c[u.Kind]++
	}
	return c
}

// mergePatch — JSON Merge Patch, RFC 7396: null удаляет поле, объекты сливаются,
// всё остальное (в том числе массивы) заменяется целиком.
func mergePatch(target, patch any) any {
	p, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	t, ok := target.(map[string]any)
	if !ok {
		t = map[string]any{}
	}
	for k, v := range p {
		if v == nil {
			delete(t, k)
			continue
		}
		t[k] = mergePatch(t[k], v)
	}
	return t
}
