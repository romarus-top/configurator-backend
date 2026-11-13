// Пакет api хранит снимок контракта OpenAPI consolem.
package api

import _ "embed"

// OpenAPI — снимок api/openapi.json consolem на коммите из api/PIN.
//
//go:embed openapi.json
var OpenAPI []byte
