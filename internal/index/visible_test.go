package index

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

// БД-6: фильтр видимости «скрыть uid X» скрывает X во всех чтениях индекса, а общий индекс не меняет.
func TestForHidesEntryInEveryRead(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	before := indexShape(idx)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	full, err := idx.List(Filter{}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	hidden := 0
	for entry := range idx.kindAll("camera") {
		x := *entry
		hidden++
		t.Run(x.UID, func(t *testing.T) {
			scoped := idx.For(func(uid string) bool { return uid != x.UID })

			if _, err := scoped.Get(x.UID); !errors.Is(err, ErrNotFound) {
				t.Errorf("Get(X) = %v, ожидали ErrNotFound", err)
			}
			page, err := scoped.List(Filter{}, "", 0)
			if err != nil {
				t.Fatal(err)
			}
			if listed(page, x.UID) || *page.Total != *full.Total-1 {
				t.Errorf("List: X в списке %v, total %d, ожидали %d", listed(page, x.UID), *page.Total, *full.Total-1)
			}
			if page, _ := scoped.List(Filter{IDs: []string{x.UID}}, "", 0); len(page.Items) != 0 {
				t.Errorf("List(ids=X) вернул %d объектов", len(page.Items))
			}
			if page, _ := scoped.List(Filter{Q: x.Name}, "", 0); listed(page, x.UID) {
				t.Error("поиск по имени нашёл X")
			}
			if page, _ := scoped.List(Filter{Kinds: []string{"camera"}, DomainID: x.DomainID}, "", 0); listed(page, x.UID) {
				t.Error("List(kind=camera) нашёл X")
			}

			seen := 0
			for _, layout := range diffLayouts {
				if paths := scoped.Paths(layout, []string{x.UID}); len(paths) != 0 {
					t.Errorf("Paths(%s, X) = %d цепочек", layout, len(paths))
				}
				for parent := range idx.byUID.all() {
					fullPage, err := idx.Children(layout, parent, "", 0)
					if err != nil || !childListed(fullPage, x.UID) {
						continue
					}
					seen++
					got, err := scoped.Children(layout, parent, "", 0)
					if err != nil {
						t.Fatalf("Children(%s, %s): %v", layout, parent, err)
					}
					if childListed(got, x.UID) || *got.ParentCount != *fullPage.ParentCount-1 {
						t.Errorf("Children(%s, %s): X в странице %v, счётчик %d, ожидали %d",
							layout, parent, childListed(got, x.UID), *got.ParentCount, *fullPage.ParentCount-1)
					}
					if want := *fullPage.ParentCount > 1; scoped.HasVisibleChild(layout, parent) != want {
						t.Errorf("HasVisibleChild(%s, %s) = %v, ожидали %v", layout, parent, !want, want)
					}
				}
				if _, err := scoped.Children(layout, x.UID, "", 0); !errors.Is(err, ErrNotFound) {
					t.Errorf("Children(%s, X) = %v, ожидали ErrNotFound", layout, err)
				}
				if scoped.HasVisibleChild(layout, x.UID) {
					t.Errorf("HasVisibleChild(%s, X) = true у невидимого X", layout)
				}
			}
			if seen == 0 {
				t.Error("X не нашёлся ни в одной раскладке дерева: тест ничего не проверил")
			}

			fullSummary, scopedSummary := idx.DomainSummary(x.DomainID, now), scoped.DomainSummary(x.DomainID, now)
			wantTotal := fullSummary.Total
			if enabled, ok := x.Properties["enabled"].(bool); !ok || enabled {
				wantTotal--
			}
			if scopedSummary.Total != wantTotal {
				t.Errorf("DomainSummary.Total = %d, ожидали %d", scopedSummary.Total, wantTotal)
			}

			if _, err := idx.Get(x.UID); err != nil {
				t.Errorf("общий индекс потерял X: %v", err)
			}
			if _, err := scoped.Shared().Get(x.UID); err != nil {
				t.Errorf("Shared() не снял фильтр: %v", err)
			}
		})
	}
	if hidden == 0 {
		t.Fatal("в тестовом снимке нет камер")
	}
	if got := indexShape(idx); !reflect.DeepEqual(got, before) {
		t.Errorf("общий индекс изменился:\n%s", shapeDiff(got, before))
	}
}

func TestForNilReturnsSharedIndex(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	if idx.For(nil) != idx {
		t.Error("For(nil) должен вернуть сам индекс: заглушка К-32 не копирует индекс на запрос")
	}
	if idx.Shared() != idx {
		t.Error("Shared() индекса без фильтра должен вернуть сам индекс")
	}
}

// Кэш хранит только общий индекс: правка, построенная из копии с фильтром, фильтр не переносит.
func TestCacheStoresIndexWithoutVisibility(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	var hiddenUID string
	for entry := range idx.kindAll("camera") {
		hiddenUID = entry.UID
		break
	}
	scoped := idx.For(func(uid string) bool { return uid != hiddenUID })
	cache := NewCache(time.Now)
	defer cache.Close()
	key := Key{Generation: 1}
	if _, err := cache.Get(context.Background(), key, func(context.Context) (*Index, error) { return scoped, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Current(key).Get(hiddenUID); err != nil {
		t.Errorf("построение: кэш сохранил фильтр: %v", err)
	}
	if _, _, err := cache.Update(key, func(*Index) *Index { return scoped.WithStatus(hiddenUID, Status{Link: "offline"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Current(key).Get(hiddenUID); err != nil {
		t.Errorf("Update: кэш сохранил фильтр: %v", err)
	}
	if _, _, err := cache.Refresh(context.Background(), key, func(context.Context, *Index) (*Index, error) { return scoped, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Current(key).Get(hiddenUID); err != nil {
		t.Errorf("Refresh: кэш сохранил фильтр: %v", err)
	}
}

func listed(page ListPage, uid string) bool {
	return slices.ContainsFunc(page.Items, func(item ListItem) bool { return item.Entry.UID == uid })
}

func childListed(page TreePage, uid string) bool {
	return slices.ContainsFunc(page.Items, func(entry Entry) bool { return entry.UID == uid })
}

// ФВ-4: Scope несёт признак «только чтение»; Shared снимает его вместе с фильтром.
func TestForScopeReadOnly(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	var ro, hidden string
	for entry := range idx.kindAll("camera") {
		ro = entry.UID
		break
	}
	for entry := range idx.kindAll("server") {
		hidden = entry.UID
		break
	}
	if ro == "" || hidden == "" {
		t.Fatal("в тестовом снимке нет камеры или сервера")
	}
	if idx.ForScope(Scope{}) != idx {
		t.Error("ForScope(Scope{}) должен вернуть сам индекс")
	}
	if idx.ReadOnly(ro) {
		t.Error("общий индекс: ReadOnly без фильтра должен быть false")
	}
	scoped := idx.ForScope(Scope{
		Visible:  func(uid string) bool { return uid != hidden },
		ReadOnly: func(uid string) bool { return uid == ro },
	})
	if !scoped.ReadOnly(ro) || scoped.ReadOnly(hidden) {
		t.Errorf("ReadOnly: %v для R, %v для скрытой", scoped.ReadOnly(ro), scoped.ReadOnly(hidden))
	}
	if _, err := scoped.Get(hidden); err == nil {
		t.Error("скрытая камера видна через ForScope")
	}
	if _, err := scoped.Get(ro); err != nil {
		t.Errorf("камера только для чтения не видна: %v", err)
	}
	onlyRO := idx.ForScope(Scope{ReadOnly: func(uid string) bool { return uid == ro }})
	if onlyRO == idx || !onlyRO.ReadOnly(ro) {
		t.Error("ForScope только с ReadOnly должен вернуть копию с признаком")
	}
	if shared := scoped.Shared(); shared.ReadOnly(ro) {
		t.Error("Shared() перенёс признак только для чтения")
	}
	if idx.For(func(string) bool { return true }).ReadOnly(ro) {
		t.Error("For(v) не задаёт только чтение")
	}
}
