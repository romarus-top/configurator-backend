// Пакет extid переводит uid NGP во внешний uid контракта (ADR-015).
package extid

import (
	"crypto/sha1"
	"fmt"
	"maps"
	"regexp"
	"sync/atomic"
)

// Namespace — пространство имён UUID v5 для uid NGP (ADR-015).
const Namespace = "e6618930-7e39-5fee-b783-942d448af4d5"

// Каноническая форма UUID в нижнем регистре: ../consolem/api/contract.js:9
var canonical = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var namespaceBytes = mustParse(Namespace)

// aliases — таблица «uid NGP → внешний uid» режима стенда (В-84, риск Р-1 плана С-стенд):
// сброс пересоздаёт детектор, NGP выдаёт ему новый uid, а набор тестов знает прежний внешний.
// Вне режима стенда таблица пустая.
var aliases atomic.Pointer[map[string]string]

// SetAliases заменяет таблицу псевдонимов; nil или пустая таблица её снимает. Таблицу задаёт
// только режим стенда (CONFIGURATOR_TEST_STAND=ngp) из записи состояния стенда в SharedKV.
func SetAliases(table map[string]string) {
	if len(table) == 0 {
		aliases.Store(nil)
		return
	}
	copied := maps.Clone(table)
	aliases.Store(&copied)
}

// FromNGP возвращает внешний uid: псевдоним из SetAliases, если он есть, иначе Hash.
func FromNGP(ngpUID string) string {
	if table := aliases.Load(); table != nil {
		if uid, ok := (*table)[ngpUID]; ok {
			return uid
		}
	}
	return Hash(ngpUID)
}

// Hash возвращает внешний uid без псевдонимов: uid в форме UUID в нижнем регистре — как есть,
// остальные — UUID v5 от uid (RFC 9562, раздел 5.5). Бакенд uid NGP не разбирает.
func Hash(ngpUID string) string {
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
