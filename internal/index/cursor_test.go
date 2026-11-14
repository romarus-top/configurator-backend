package index

import (
	"encoding/base64"
	"errors"
	"testing"
)

func TestCursorRoundTrip(t *testing.T) {
	cursor := EncodeCursor("tree:folders", "2:folder-uid")
	key, err := DecodeCursor("tree:folders", cursor)
	if err != nil {
		t.Fatalf("DecodeCursor() error = %v", err)
	}
	if key != "2:folder-uid" {
		t.Errorf("DecodeCursor() key = %q, want %q", key, "2:folder-uid")
	}
}

func TestCursorScopeMismatch(t *testing.T) {
	cursor := EncodeCursor("tree:folders", "2:folder-uid")
	if _, err := DecodeCursor("tree:servers", cursor); !errors.Is(err, ErrBadCursor) {
		t.Errorf("DecodeCursor() error = %v, want ErrBadCursor", err)
	}
}

func TestCursorRejectsGarbage(t *testing.T) {
	encodedJSON := base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"tree:folders"}`))
	for _, cursor := range []string{"not base64!", "", encodedJSON} {
		t.Run(cursor, func(t *testing.T) {
			if _, err := DecodeCursor("tree:folders", cursor); !errors.Is(err, ErrBadCursor) {
				t.Errorf("DecodeCursor(%q) error = %v, want ErrBadCursor", cursor, err)
			}
		})
	}
}
