// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"bytes"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

// slotLoadPagePrefix is the URL prefix the page is mounted under. The Vite
// build sets base: "/slots/", so its index.html references its hashed assets
// under the same prefix.
const slotLoadPagePrefix = "/slots"

// NewSlotLoadPageHandler serves the embedded React frontend (frontend/dist,
// carried by the root assets.go) at GET /slots. The client polls /api/slots
// every 1.5 s and renders one row per provider.
//
// dist is the frontend/dist sub-tree, opened by main with fs.Sub. `/slots`
// (and `/slots/` and `/slots/index.html`) serve the document; a path under
// `/slots/` naming a real file is served as an immutable, content-hashed
// asset; any other path is a 404. There are no client-side routes, so a
// missing asset is a 404 rather than an HTML 200. A missing index.html — a
// binary built without `make frontend` — is a 503 rather than an empty 200.
//
// Assets are read with fs.ReadFile + http.ServeContent rather than
// http.FileServer(http.FS(dist)): FileServer maps req.URL.Path into the FS
// with a leading slash, which fs.Sub rejects, so every asset 404s under the
// FileServer form while index.html still serves.
func NewSlotLoadPageHandler(dist fs.FS) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		resp.Header().Set("X-Content-Type-Options", "nosniff")
		if dist == nil {
			http.Error(resp, "frontend not built", http.StatusServiceUnavailable)
			return
		}
		path := strings.TrimPrefix(req.URL.Path, slotLoadPagePrefix)
		path = strings.TrimPrefix(path, "/")
		if path == "" || path == "index.html" {
			index, err := fs.ReadFile(dist, "index.html")
			if err != nil {
				http.Error(resp, "frontend not built", http.StatusServiceUnavailable)
				return
			}
			resp.Header().Set("Content-Type", "text/html; charset=utf-8")
			resp.Header().Set("Cache-Control", "no-store")
			if req.Method == http.MethodHead {
				return
			}
			_, _ = resp.Write(index)
			return
		}
		data, err := fs.ReadFile(dist, path)
		if err != nil {
			http.NotFound(resp, req)
			return
		}
		// Vite emits content-hashed asset names, so an asset's bytes never
		// change under a given URL.
		resp.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeContent(resp, req, path, time.Time{}, bytes.NewReader(data))
	})
}
