package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Measure the HTTP handlers used for a page refresh and cross-page selection.
func BenchmarkLibrary(b *testing.B) {
	store := b.TempDir()
	var first string
	for i := 0; i < 512; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
		if i == 0 {
			first = id
		}
		dir := filepath.Join(store, id)
		f := File{ID: id, Name: "clip.mp4", Created: int64(i)}
		meta, _ := json.Marshal(f)
		if err := os.MkdirAll(filepath.Join(dir, "files"), 0700); err != nil {
			b.Fatal(err)
		}
		for path, data := range map[string][]byte{filepath.Join(dir, "meta.json"): meta, payloadPath(dir, f.Name): {1}} {
			if err := os.WriteFile(path, data, 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	h, closeCatalog := app(store, "127.0.0.1", 8787)
	b.Cleanup(closeCatalog)
	for _, tc := range []struct{ name, method, path, body string }{
		{"Page", "GET", "/api/files?page=1", ""},
		{"PageAfterChange", "GET", "/api/files?page=1", ""},
		{"PresentOne", "POST", "/api/files/present", "id=" + first},
	} {
		b.Run(tc.name, func(b *testing.B) {
			call := func() {
				if tc.name == "PageAfterChange" {
					if err := os.WriteFile(filepath.Join(store, first, "files", "clip.mp4"), []byte{1}, 0600); err != nil {
						b.Fatal(err)
					}
				}
				r := httptest.NewRequest(tc.method, "http://127.0.0.1:8787"+tc.path, strings.NewReader(tc.body))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != 200 || tc.method == "POST" && !strings.Contains(w.Body.String(), first) {
					b.Fatal(w.Code, w.Body)
				}
			}
			call()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				call()
			}
		})
	}
}
