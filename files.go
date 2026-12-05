package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"strings"
	"time"

	qr "github.com/skip2/go-qrcode"
)

//go:embed public/media-types.json
var mediaTypeData []byte

//go:embed public/*
var assets embed.FS

type File struct {
	Device  string `json:"device,omitempty"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Created int64  `json:"created"`
}

var validID = regexp.MustCompile("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")

func newID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func app(store, ip string, port int) (http.Handler, func()) {
	origin := ""
	if ip != "" {
		origin = fmt.Sprintf("http://%s:%d", ip, port)
	}
	mux := http.NewServeMux()
	var mediaTypes map[string]string
	if err := json.Unmarshal(mediaTypeData, &mediaTypes); err != nil {
		panic(err)
	}
	reply := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	fail := func(w http.ResponseWriter, status int, msg string) { reply(w, status, map[string]string{"error": msg}) }
	read := func(id string) (File, error) {
		var f File
		if !validID.MatchString(id) {
			return f, os.ErrNotExist
		}
		b, e := os.ReadFile(filepath.Join(store, id, "meta.json"))
		if e == nil {
			e = json.Unmarshal(b, &f)
		}
		return f, e
	}
	writeQR := func(w http.ResponseWriter, target string) {
		if origin == "" {
			fail(w, 503, "请先连接局域网")
			return
		}
		b, e := qr.Encode(origin+target, qr.Medium, 320)
		if e != nil {
			fail(w, 500, "二维码生成失败")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(b)
	}
	mux.HandleFunc("GET /api/upload/qr", func(w http.ResponseWriter, r *http.Request) { writeQR(w, "/shared.html") })
	mux.HandleFunc("GET /api/shared/qr", func(w http.ResponseWriter, r *http.Request) { writeQR(w, "/shared.html") })
	localDesktop := func(r *http.Request) bool {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		return err == nil && (net.ParseIP(host).IsLoopback() || host == ip)
	}
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"origin": origin, "canOpenFolder": localDesktop(r)})
	})
	mux.HandleFunc("POST /api/files/{id}/folder", func(w http.ResponseWriter, r *http.Request) {
		if !localDesktop(r) || r.Header.Get("X-Jinchuan-Action") != "open-folder" {
			fail(w, 403, "请在运行近传的电脑上打开文件夹")
			return
		}
		id := r.PathValue("id")
		if _, err := read(id); err != nil {
			fail(w, 404, "文件已移除")
			return
		}
		dir := filepath.Join(store, id, "files")
		cmd := exec.Command("explorer.exe", dir)
		if err := cmd.Start(); err != nil {
			fail(w, 500, "无法打开文件夹")
			return
		}
		go cmd.Wait()
		w.WriteHeader(http.StatusNoContent)
	})
	catalogue := &catalog{}
	registerCatalog(mux, catalogue, store, read, reply)
	registerUploads(mux, store, reply)
	mux.HandleFunc("POST /api/files", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			fail(w, 415, "文件格式错误")
			return
		}
		name, e := url.PathUnescape(r.Header.Get("X-File-Name"))
		if e != nil || name == "" || strings.ContainsAny(name, "/\\\r\n\x00") || len([]rune(name)) > 255 {
			fail(w, 400, "文件名无效")
			return
		}
		tmp, e := os.MkdirTemp(store, ".upload-")
		if e != nil {
			fail(w, 500, "无法写入磁盘")
			return
		}
		defer os.RemoveAll(tmp)
		if e = os.Mkdir(filepath.Join(tmp, "files"), 0700); e != nil {
			fail(w, 500, "无法创建存储目录")
			return
		}
		dst, e := os.Create(payloadPath(tmp, name))
		if e != nil {
			fail(w, 500, "无法创建文件")
			return
		}
		size, e := io.Copy(dst, r.Body)
		closeErr := dst.Close()
		if e != nil || closeErr != nil {
			fail(w, 500, "文件写入未完成")
			return
		}
		device, err := url.PathUnescape(r.Header.Get("X-Upload-Device"))
		device = strings.TrimSpace(device)
		if err != nil || len([]rune(device)) > 40 || strings.ContainsAny(device, "\r\n\x00") {
			device = ""
		}
		f := File{ID: newID(), Name: name, Size: size, Created: time.Now().UnixMilli(), Device: device}
		if publishFile(store, tmp, f) != nil {
			fail(w, 500, "文件保存失败")
			return
		}

		reply(w, 201, f)
	})
	for _, pattern := range []string{"GET /api/files/{id}", "DELETE /api/files/{id}", "GET /download/{id}", "GET /media/{id}", "GET /api/files/{id}/qr"} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			f, e := read(id)
			if e != nil {
				fail(w, 404, "文件已移除或链接无效")
				return
			}
			switch {
			case r.Method == "DELETE":
				retired := filepath.Join(store, ".deleted-"+id)
				if os.Rename(filepath.Join(store, id), retired) != nil {
					fail(w, 409, "文件正在使用")
					return
				}

				if os.RemoveAll(retired) != nil {
					fail(w, 500, "磁盘清理失败")
					return
				}
				w.WriteHeader(204)

			case strings.HasPrefix(r.URL.Path, "/media/"):
				mediaType := mediaTypes[strings.ToLower(strings.TrimPrefix(filepath.Ext(f.Name), "."))]

				if mediaType == "" {
					fail(w, 415, "此类型无法预览")
					return
				}
				w.Header().Set("Content-Type", mediaType)
				w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": f.Name}))
				w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
				http.ServeFile(w, r, payloadPath(filepath.Join(store, id), f.Name))
			case strings.HasPrefix(r.URL.Path, "/download/"):
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
				http.ServeFile(w, r, payloadPath(filepath.Join(store, id), f.Name))
			case strings.HasSuffix(r.URL.Path, "/qr"):
				writeQR(w, "/receive/"+id)
			default:
				reply(w, 200, f)
			}
		})
	}
	mux.HandleFunc("GET /receive/{id}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := assets.ReadFile("public/receive.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	sub, _ := fs.Sub(assets, "public")
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, p, e := net.SplitHostPort(r.Host)
		if e != nil || p != fmt.Sprint(port) || (h != "127.0.0.1" && h != "localhost" && h != ip) {
			http.Error(w, "Forbidden", 403)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
	return handler, func() {
		catalogue.mu.Lock()
		defer catalogue.mu.Unlock()
		catalogue.changes.close()
		catalogue.valid = false
	}
}
