package journal

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"configurator-backend/internal/extid"

	"google.golang.org/protobuf/proto"
)

// bodyID отделяет ключи журнала от внешних ID объектов префиксом journal.
func bodyID(body proto.Message, node string, at time.Time) string {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(body)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	name := strings.Join([]string{
		"journal", string(body.ProtoReflect().Descriptor().FullName()), node,
		at.UTC().Format(time.RFC3339Nano), hex.EncodeToString(digest[:]),
	}, "\x00")
	return extid.Hash(name)
}
