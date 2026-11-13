// Пакет extid переводит uid NGP во внешний uid контракта (ADR-015).
package extid

import (
	"crypto/sha1"
	"fmt"
	"regexp"
)

// Namespace — пространство имён UUID v5 для uid NGP (ADR-015).
const Namespace = "e6618930-7e39-5fee-b783-942d448af4d5"

// Каноническая форма UUID в нижнем регистре: ../consolem/api/contract.js:9
var canonical = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var namespaceBytes = mustParse(Namespace)

// FromNGP возвращает внешний uid: uid в форме UUID в нижнем регистре — как есть,
// остальные — UUID v5 от uid (RFC 9562, раздел 5.5). Бакенд uid NGP не разбирает.
func FromNGP(ngpUID string) string {
	if canonical.MatchString(ngpUID) {
		return ngpUID
	}
	h := sha1.New()
	h.Write(namespaceBytes[:])
	h.Write([]byte(ngpUID))
	sum := h.Sum(nil)
	var u [16]byte
	copy(u[:], sum[:16])
	u[6] = u[6]&0x0f | 0x50 // версия 5
	u[8] = u[8]&0x3f | 0x80 // вариант RFC 9562
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

func mustParse(s string) [16]byte {
	var b [16]byte
	if _, err := fmt.Sscanf(s, "%2x%2x%2x%2x-%2x%2x-%2x%2x-%2x%2x-%2x%2x%2x%2x%2x%2x",
		&b[0], &b[1], &b[2], &b[3], &b[4], &b[5], &b[6], &b[7],
		&b[8], &b[9], &b[10], &b[11], &b[12], &b[13], &b[14], &b[15]); err != nil {
		panic(err)
	}
	return b
}
