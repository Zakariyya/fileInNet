package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"

	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Exercise the same routes used by the mobile page with an isolated storage directory.
func FuzzChunkPublishAndExternalRemoval(f *testing.F) {
	f.Add(uint8(0), uint8(193), byte(239))
	f.Add(uint8(5), uint8(0), byte(0))
	f.Fuzz(func(t *testing.T, order, tail, salt uint8) {
		store := t.TempDir()
		handler, closeCatalog := app(store, "127.0.0.1", 8787)
		t.Cleanup(closeCatalog)
		call := func(method, path string, body []byte) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec
		}
		total := func() int {
			var page struct{ Total int }
			r := call("GET", "/api/files?page=1", nil)
			if e := json.Unmarshal(r.Body.Bytes(), &page); e != nil {
				t.Fatal(e)
			}
			return page.Total
		}
		data := make([]byte, 2*partBytes+int64(tail)+1)
		for i := range data {
			data[i] = byte(i%239+int(int64(i)/partBytes)) ^ salt
		}
		makeFile := func() string {
			res := call("POST", "/api/uploads", []byte(fmt.Sprintf(`{"name":"平板视频.mp4","size":%d,"device":"iPad"}`, len(data))))
			var s struct{ ID string }
			if json.Unmarshal(res.Body.Bytes(), &s) != nil || s.ID == "" {
				t.Fatal(res.Body.String())
			}
			route := "/api/uploads/" + s.ID
			if call("PUT", route+"/0", data[:12]).Code != 400 {
				t.Fatal("short chunk accepted")
			}
			if call("POST", route+"/complete", nil).Code != 409 {
				t.Fatal("published incomplete file")
			}
			var wg sync.WaitGroup
			orders := [6][3]int64{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
			for _, index := range orders[order%6] {
				wg.Add(1)
				go func() {
					defer wg.Done()
					a := index * partBytes
					b := min(a+partBytes, int64(len(data)))
					if call("PUT", fmt.Sprintf("%s/%d", route, index), data[a:b]).Code != 204 {
						t.Error("write failed")
					}
				}()
			}
			wg.Wait()
			if call("PUT", route+"/0", data[:partBytes]).Code != 204 {
				t.Fatal("retry failed")
			}
			if total() != 0 {
				t.Fatal("unpublished file is visible")
			}
			if call("POST", route+"/complete", nil).Code != 201 || call("POST", route+"/complete", nil).Code != 204 {
				t.Fatal("completion failed")
			}
			got, _ := io.ReadAll(call("GET", "/download/"+s.ID, nil).Body)
			if sha256.Sum256(got) != sha256.Sum256(data) {
				t.Fatal("download differs")
			}
			if total() != 1 {
				t.Fatal("published file missing")
			}
			return s.ID
		}
		first := makeFile()
		if err := os.RemoveAll(filepath.Join(store, first)); err != nil {
			t.Fatal(err)
		}
		if total() != 0 {
			t.Fatal("deleted directory stayed in cache")
		}
		second := makeFile()
		if err := os.Remove(payloadPath(filepath.Join(store, second), "平板视频.mp4")); err != nil {
			t.Fatal(err)
		}
		if total() != 0 {
			t.Fatal("deleted payload stayed in cache")
		}
	})
}
