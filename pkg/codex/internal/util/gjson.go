// Copyright (c) 2025-2026 Luis Pater and Router-For.ME (CLIProxyAPI). MIT License.
// Modifications Copyright (c) 2026 Benjamin Borbe.
// Ported from github.com/router-for-me/CLIProxyAPI internal/util/gjson.go;
// full license text in THIRD_PARTY_NOTICES.md at the repository root.

package util

import (
	"unsafe"

	gjson "github.com/MoeForge/moego/ojson"
)

// GetGJSONBytesNoCopy returns a GJSON result that may reference data directly.
// Callers must not retain the result or mutate data while using it.
func GetGJSONBytesNoCopy(data []byte, path string) gjson.Result {
	if len(data) == 0 {
		return gjson.Result{}
	}
	return gjson.GetBytesNoCopy(data, path)
}

// ParseGJSONBytesNoCopy parses data into a GJSON result that references data
// directly. gjson.ParseBytes copies the whole document, which is prohibitive
// for multi-megabyte payloads. Callers must not retain the result or mutate
// data while using it.
func ParseGJSONBytesNoCopy(data []byte) gjson.Result {
	if len(data) == 0 {
		return gjson.Result{}
	}
	return gjson.Parse(unsafe.String(unsafe.SliceData(data), len(data)))
}
