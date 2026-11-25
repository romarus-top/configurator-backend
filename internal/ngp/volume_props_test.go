package ngp

import (
	"context"
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// Т1-1: NGP читает путь тома только из свойств, вложенных в volume_type, или из группы
// connection_params (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1342-1366).
func TestChangeUnitNestedAndGroup(t *testing.T) {
	unit, err := changeUnit("", "ArchiveVolume", map[string]any{
		"volume_type": Nested{Value: "block", Props: map[string]any{
			"connection_params": PropGroup{"path": "/mnt/diskd/a.afs"},
		}},
		"volume_size": uint64(1 << 30),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(unit.GetProperties()) != 2 {
		t.Fatalf("верхних свойств %d, ждали 2", len(unit.GetProperties()))
	}
	volumeType := unit.GetProperties()[1]
	if volumeType.GetId() != "volume_type" || volumeType.GetValueString() != "block" {
		t.Fatalf("volume_type = %v", volumeType)
	}
	nested := volumeType.GetProperties()
	if len(nested) != 1 || nested[0].GetId() != "connection_params" {
		t.Fatalf("вложенные = %v", nested)
	}
	group := nested[0].GetValueProperties().GetProperties()
	if len(group) != 1 || group[0].GetId() != "path" || group[0].GetValueString() != "/mnt/diskd/a.afs" {
		t.Fatalf("группа = %v", group)
	}
}

// Т1-2: у object-тома путь лежит в группе connection_params; секреты группы не выходят.
func TestPublicPropertiesConnectionParams(t *testing.T) {
	str := func(id, v string) *configpb.PropertyDescriptor {
		return &configpb.PropertyDescriptor{Id: id, Value: &configpb.PropertyDescriptor_ValueString{ValueString: v}}
	}
	props := publicProperties([]*configpb.PropertyDescriptor{
		str("volume_id", "13586b8b"),
		{Id: "connection_params", Value: &configpb.PropertyDescriptor_ValueProperties{
			ValueProperties: &configpb.PropertyDescriptorGroup{Properties: []*configpb.PropertyDescriptor{
				str("schema", "file"), str("path", "/mnt/diskf/t1"), str("password", "secret"),
			}},
		}},
	}, nil)
	params, ok := props["connection_params"].(map[string]any)
	if !ok {
		t.Fatalf("connection_params = %#v", props["connection_params"])
	}
	if params["path"] != "/mnt/diskf/t1" || params["schema"] != "file" {
		t.Fatalf("connection_params = %v", params)
	}
	if _, leaked := params["password"]; leaked {
		t.Fatal("пароль из connection_params попал в свойства")
	}
}

// Кэш корней: второй вызов в пределах RootsTTL не идёт в NGP, после срока — идёт снова.
func TestCachedRootsTTL(t *testing.T) {
	clock := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	c := &Conn{}
	c.roots.now = func() time.Time { return clock }
	c.roots.items = map[string]rootCacheItem{"Node1": {disks: []Disk{{Path: "/mnt/diskd"}}, at: clock}}
	disks, err := c.CachedRoots(context.Background(), "Node1")
	if err != nil || len(disks) != 1 || disks[0].Path != "/mnt/diskd" {
		t.Fatalf("из кэша = %v, %v", disks, err)
	}
	clock = clock.Add(RootsTTL)
	defer func() {
		// Срок вышел: CachedRoots идёт в NGP, а у пустого Conn канала нет.
		if recover() == nil {
			t.Fatal("после срока кэш не перечитан")
		}
	}()
	_, _ = c.CachedRoots(context.Background(), "Node1")
}

// Т1и-2: у object-тома SMB учётная запись — в группе connection_params (стенд, том AntiqueWhite;
// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1991-2016). Наличие пароля отмечается в secrets,
// а ключ шифрования тома aes_key_hex в свойства не попадает.
func TestSecretsInsideConnectionParams(t *testing.T) {
	str := func(id, v string) *configpb.PropertyDescriptor {
		return &configpb.PropertyDescriptor{Id: id, Value: &configpb.PropertyDescriptor_ValueString{ValueString: v}}
	}
	properties := []*configpb.PropertyDescriptor{
		str("aes_key_hex", "00ff"),
		{Id: "connection_params", Value: &configpb.PropertyDescriptor_ValueProperties{
			ValueProperties: &configpb.PropertyDescriptorGroup{Properties: []*configpb.PropertyDescriptor{
				str("schema", "smb"), str("host", "192.168.1.138"), str("user", "u"), str("password", "p"),
			}},
		}},
	}
	set := secretsSet(properties)
	if !set["password"] || !set["user"] {
		t.Fatalf("secretsSet = %v, ждали password и user", set)
	}
	props := publicProperties(properties, nil)
	if _, ok := props["aes_key_hex"]; ok {
		t.Fatal("aes_key_hex попал в свойства")
	}
}
