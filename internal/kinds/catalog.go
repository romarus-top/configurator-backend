package kinds

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"configurator-backend/internal/rulecomp"
)

//go:embed data/kinds.json
var embeddedKinds []byte

type Catalog struct {
	// layouts — id раскладок дерева из layouts, в порядке файла
	layouts []string
	// groups — id групп раскладок (TreeLayout.groups), во всех раскладках
	groups     []string
	list       []byte
	etag       string
	kinds      map[string]catalogKind
	searchable map[string]map[string]struct{}
}

type catalogKind struct {
	data       []byte
	schema     []byte
	etag       string
	implements []string
}

var embeddedCatalog = func() *Catalog {
	raw, err := applyRuleCatalog(embeddedKinds, rulecomp.Catalog())
	if err != nil {
		panic(fmt.Sprintf("справочник правил в kinds.json: %v", err))
	}
	catalog, err := Load(raw)
	if err != nil {
		panic(fmt.Sprintf("разобрать встроенный kinds.json: %v", err))
	}
	return catalog
}()

// Default — каталог из встроенного kinds.json со справочником правил rulecomp (X23); один на процесс.
func Default() *Catalog {
	return embeddedCatalog
}

func Load(data ...[]byte) (*Catalog, error) {
	if len(data) > 1 {
		return nil, fmt.Errorf("Load принимает не более одного набора байтов")
	}
	raw := embeddedKinds
	if len(data) == 1 {
		raw = data[0]
	}

	var document struct {
		Items    []json.RawMessage `json:"items"`
		Profiles []json.RawMessage `json:"profiles"`
		Layouts  []json.RawMessage `json:"layouts"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("разобрать JSON: %w", err)
	}
	if len(document.Items) == 0 {
		return nil, fmt.Errorf("items отсутствует или пуст")
	}
	if document.Profiles == nil {
		return nil, fmt.Errorf("profiles отсутствует")
	}
	// KindsList.layouts обязательно с контракта 0.32.0
	if document.Layouts == nil {
		return nil, fmt.Errorf("layouts отсутствует")
	}
	layouts := make([]string, 0, len(document.Layouts))
	var groups []string
	for _, rawLayout := range document.Layouts {
		var layout struct {
			ID     string `json:"id"`
			Groups []struct {
				ID string `json:"id"`
			} `json:"groups"`
		}
		if err := json.Unmarshal(rawLayout, &layout); err != nil || layout.ID == "" {
			return nil, fmt.Errorf("у раскладки нет id")
		}
		layouts = append(layouts, layout.ID)
		for _, group := range layout.Groups {
			groups = append(groups, group.ID)
		}
	}

	catalog := &Catalog{
		layouts:    layouts,
		groups:     groups,
		etag:       makeETag(raw),
		kinds:      make(map[string]catalogKind, len(document.Items)),
		searchable: make(map[string]map[string]struct{}, len(document.Items)),
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return nil, fmt.Errorf("сжать перечень: %w", err)
	}
	catalog.list = compact.Bytes()

	for _, rawKind := range document.Items {
		var header struct {
			Kind       string          `json:"kind"`
			Label      json.RawMessage `json:"label"`
			Parents    json.RawMessage `json:"parents"`
			Schema     json.RawMessage `json:"schema"`
			Implements []string        `json:"implements"`
		}
		if err := json.Unmarshal(rawKind, &header); err != nil {
			return nil, fmt.Errorf("разобрать вид: %w", err)
		}
		if header.Kind == "" {
			return nil, fmt.Errorf("у вида нет kind")
		}
		if _, exists := catalog.kinds[header.Kind]; exists {
			return nil, fmt.Errorf("вид %q повторяется", header.Kind)
		}
		if len(header.Label) == 0 || bytes.Equal(header.Label, []byte("null")) {
			return nil, fmt.Errorf("у вида %q нет label", header.Kind)
		}
		if len(header.Parents) == 0 || bytes.Equal(header.Parents, []byte("null")) {
			return nil, fmt.Errorf("у вида %q нет parents", header.Kind)
		}
		if len(header.Schema) == 0 || bytes.Equal(header.Schema, []byte("null")) {
			return nil, fmt.Errorf("у вида %q нет schema", header.Kind)
		}

		var schema struct {
			Properties map[string]struct {
				XSearch bool `json:"x-search"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(header.Schema, &schema); err != nil {
			return nil, fmt.Errorf("разобрать схему вида %q: %w", header.Kind, err)
		}

		kindData, err := compactJSON(rawKind)
		if err != nil {
			return nil, fmt.Errorf("сжать вид %q: %w", header.Kind, err)
		}
		schemaData, err := compactJSON(header.Schema)
		if err != nil {
			return nil, fmt.Errorf("сжать схему вида %q: %w", header.Kind, err)
		}
		catalog.kinds[header.Kind] = catalogKind{
			data:       kindData,
			schema:     schemaData,
			etag:       makeETag(kindData),
			implements: slices.Clone(header.Implements),
		}

		searchable := make(map[string]struct{})
		for name, property := range schema.Properties {
			if property.XSearch {
				searchable[name] = struct{}{}
			}
		}
		catalog.searchable[header.Kind] = searchable
	}

	for _, rawProfile := range document.Profiles {
		var profile struct {
			ID         string   `json:"id"`
			Properties []string `json:"properties"`
		}
		if err := json.Unmarshal(rawProfile, &profile); err != nil {
			return nil, fmt.Errorf("разобрать профиль: %w", err)
		}
		if profile.ID == "" || profile.Properties == nil {
			return nil, fmt.Errorf("профиль должен содержать id и properties")
		}
	}
	return catalog, nil
}

func (c *Catalog) List() []byte {
	return slices.Clone(c.list)
}

func (c *Catalog) Kind(code string) ([]byte, bool) {
	kind, ok := c.kinds[code]
	if !ok {
		return nil, false
	}
	return slices.Clone(kind.data), true
}

// Len — число видов в каталоге.
func (c *Catalog) Len() int {
	return len(c.kinds)
}

func (c *Catalog) ETag() string {
	return c.etag
}

func (c *Catalog) KindETag(code string) (string, bool) {
	kind, ok := c.kinds[code]
	if !ok {
		return "", false
	}
	return kind.etag, true
}

func (c *Catalog) Schema(code string) ([]byte, bool) {
	kind, ok := c.kinds[code]
	if !ok {
		return nil, false
	}
	return slices.Clone(kind.schema), true
}

func compactJSON(data []byte) ([]byte, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		return nil, err
	}
	return compact.Bytes(), nil
}

func makeETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// Layouts — id раскладок дерева, которые каталог объявляет в GET /kinds → layouts.
func (c *Catalog) Layouts() []string {
	return slices.Clone(c.layouts)
}

// LayoutGroups — id групп раскладок дерева (виртуальные узлы без объекта).
func (c *Catalog) LayoutGroups() []string {
	return slices.Clone(c.groups)
}
