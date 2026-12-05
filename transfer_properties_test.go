package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"

	qr "github.com/skip2/go-qrcode"
)

func FuzzSharedCopy(f *testing.F) {
	f.Add([]byte("original video"), uint16(4))
	f.Add([]byte{}, uint16(0))
	f.Fuzz(func(t *testing.T, data []byte, position uint16) {
		if len(data) > 65536 {
			return
		}
		store := t.TempDir()
		const host = "http://127.0.0.1:8787"
		const lan = "http://192.168.1.99:8787"
		const name = "同名视频.mp4"
		h, closeCatalog := app(store, "192.168.1.99", 8787)
		t.Cleanup(closeCatalog)
		call := func(method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, host+path, bytes.NewReader(body))
			for k, v := range headers {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		var ids []string
		for _, dev := range []string{"手机", "iPad"} {
			w := call("POST", "/api/files", data, map[string]string{"Content-Type": "application/octet-stream", "X-File-Name": url.PathEscape(name), "X-Upload-Device": url.PathEscape(dev)})
			var file File
			if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &file) != nil || file.Name != name || file.Device != dev || file.Size != int64(len(data)) {
				t.Fatal(w.Code, w.Body)
			}
			ids = append(ids, file.ID)
		}
		if ids[0] == ids[1] {
			t.Fatal("duplicate filename reused an ID")
		}
		if w := call("DELETE", "/api/files/"+ids[0], nil, nil); w.Code != 204 {
			t.Fatal(w.Code)
		}
		w := call("GET", "/download/"+ids[1], nil, nil)
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
			t.Fatal("download differs")
		}
		if len(data) > 0 {
			start := int(position) % len(data)
			w = call("GET", "/media/"+ids[1], nil, map[string]string{"Range": fmt.Sprintf("bytes=%d-", start)})
			if w.Code != 206 || w.Header().Get("Content-Type") != "video/mp4" || !bytes.Equal(w.Body.Bytes(), data[start:]) {
				t.Fatal("media seek differs")
			}
		}
		for route, target := range map[string]string{"/api/shared/qr": "/shared.html", "/api/files/" + ids[1] + "/qr": "/receive/" + ids[1]} {
			want, err := qr.Encode(lan+target, qr.Medium, 320)
			if err != nil {
				t.Fatal(err)
			}
			w = call("GET", route, nil, nil)
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) {
				t.Fatal("QR does not encode the LAN URL")
			}
		}
	})
}
