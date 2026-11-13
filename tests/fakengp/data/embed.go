// Пакет data — встроенные наборы данных поддельного NGP.
package data

import _ "embed"

// OneDomain — снимок набора one-domain (consolem 590e3cc, api/fixtures/one-domain.json).
//
//go:embed one-domain.json
var OneDomain []byte
