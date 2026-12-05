package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const partBytes int64 = 4 << 20

type partialUpload struct {
	file      File
	dir       string
	parts     map[int64]bool // present and false means a writer owns this range.
	active    int
	cancelled bool
	timer     *time.Timer
}

func registerUploads(mux *http.ServeMux, store string, reply func(http.ResponseWriter, int, any)) {
	var mu sync.Mutex
	sessions := map[string]*partialUpload{}
	remove := func(s *partialUpload) {
		s.cancelled = true
		if s.active == 0 {
			delete(sessions, s.file.ID)
			s.timer.Stop()
			os.RemoveAll(s.dir)
		}
	}
	fail := func(w http.ResponseWriter, code int, msg string) { reply(w, code, map[string]string{"error": msg}) }
	mux.HandleFunc("POST /api/uploads", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name, Device string
			Size         int64
		}
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil || in.Size < 1 || in.Size > 1<<40 || in.Name == "" || len([]rune(in.Name)) > 255 || strings.ContainsAny(in.Name, "/\\\r\n\x00") {
			fail(w, 400, "文件信息无效")
			return
		}
		if len([]rune(in.Device)) > 40 || strings.ContainsAny(in.Device, "\r\n\x00") {
			in.Device = ""
		}
		f := File{ID: newID(), Name: in.Name, Size: in.Size, Device: in.Device}
		dir := filepath.Join(store, ".parts-"+f.ID)
		if err := os.Mkdir(dir, 0700); err != nil {
			fail(w, 500, "无法创建上传目录")
			return
		}
		err := os.Mkdir(filepath.Join(dir, "files"), 0700)
		if err == nil {
			err = os.WriteFile(payloadPath(dir, f.Name), nil, 0600)
		}
		if err != nil {
			os.RemoveAll(dir)
			fail(w, 500, "无法创建临时文件")
			return
		}
		s := &partialUpload{dir: dir, file: f, parts: map[int64]bool{}}
		mu.Lock()
		sessions[f.ID] = s
		s.timer = time.AfterFunc(30*time.Minute, func() {
			mu.Lock()
			defer mu.Unlock()
			if sessions[f.ID] == s && s.active == 0 {
				remove(s)
			}
		})
		mu.Unlock()
		reply(w, 201, map[string]any{"id": f.ID, "partBytes": partBytes})
	})
	mux.HandleFunc("PUT /api/uploads/{id}/{index}", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.ParseInt(r.PathValue("index"), 10, 64)
		mu.Lock()
		s := sessions[r.PathValue("id")]
		if s == nil || s.cancelled {
			mu.Unlock()
			fail(w, 404, "上传已过期")
			return
		}
		if err != nil || n < 0 || n > (s.file.Size-1)/partBytes {
			mu.Unlock()
			fail(w, 400, "分片编号无效")
			return
		}
		expected := min(partBytes, s.file.Size-n*partBytes)
		if r.ContentLength >= 0 && r.ContentLength != expected {
			mu.Unlock()
			fail(w, 400, "分片长度不符")
			return
		}
		if done, ok := s.parts[n]; ok {
			mu.Unlock()
			if done {
				w.WriteHeader(204)
			} else {
				fail(w, 409, "分片正在写入")
			}
			return
		}
		s.parts[n] = false
		s.active++
		s.timer.Stop()
		mu.Unlock()
		dst, err := os.OpenFile(payloadPath(s.dir, s.file.Name), os.O_WRONLY, 0)
		if err == nil {
			var written int64
			written, err = io.Copy(io.NewOffsetWriter(dst, n*partBytes), io.LimitReader(r.Body, expected))
			if err == nil && written != expected {
				err = io.ErrUnexpectedEOF
			}
			if err == nil && r.ContentLength < 0 {
				var one [1]byte
				_, tail := io.ReadFull(r.Body, one[:])
				if !errors.Is(tail, io.EOF) {
					err = fmt.Errorf("分片过长")
				}
			}
			if closeErr := dst.Close(); err == nil {
				err = closeErr
			}
		}
		mu.Lock()
		s.active--
		if err == nil {
			s.parts[n] = true
		} else {
			delete(s.parts, n)
		}
		if s.cancelled {
			remove(s)
		} else if s.active == 0 {
			s.timer.Reset(30 * time.Minute)
		}
		mu.Unlock()
		if err != nil {
			fail(w, 500, "分片写入失败")
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/uploads/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		mu.Lock()
		defer mu.Unlock()
		s := sessions[id]
		if s == nil || s.cancelled {
			if validID.MatchString(id) {
				if _, err := os.Stat(filepath.Join(store, id, "meta.json")); err == nil {
					w.WriteHeader(204)
					return
				}
			}
			fail(w, 404, "上传已过期")
			return
		}
		if s.active != 0 || int64(len(s.parts)) != (s.file.Size+partBytes-1)/partBytes {
			fail(w, 409, "分片尚未完成")
			return
		}
		info, err := os.Stat(payloadPath(s.dir, s.file.Name))
		if err != nil || info.Size() != s.file.Size {
			fail(w, 409, "文件不完整")
			return
		}
		s.file.Created = time.Now().UnixMilli()
		b, _ := json.Marshal(s.file)
		if os.WriteFile(filepath.Join(s.dir, "meta.json"), b, 0600) != nil || os.Rename(s.dir, filepath.Join(store, id)) != nil {
			fail(w, 500, "无法发布文件")
			return
		}
		delete(sessions, id)
		s.timer.Stop()
		reply(w, 201, s.file)
	})
	mux.HandleFunc("DELETE /api/uploads/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if s := sessions[r.PathValue("id")]; s != nil {
			remove(s)
		}
		mu.Unlock()
		w.WriteHeader(204)
	})
}
