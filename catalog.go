package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type catalog struct {
	mu       sync.Mutex
	rows     []File
	revision uint64
	ids      map[string]bool
	changes  directoryChanges
	valid    bool
}

func (c *catalog) load(store string, read func(string) (File, error)) ([]File, map[string]bool, uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.changes.changed(store) && c.valid {
		return c.rows, c.ids, c.revision, nil
	}
	c.valid = false
	entries, err := os.ReadDir(store)
	if err != nil {
		return nil, nil, 0, err
	}
	rows := make([]File, 0, len(entries))
	ids := make(map[string]bool)
	cacheable := true
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !validID.MatchString(id) {
			continue
		}
		dir := filepath.Join(store, id)
		info, err := os.Lstat(filepath.Join(dir, "meta.json"))
		if err != nil || !info.Mode().IsRegular() {
			if err != nil && !os.IsNotExist(err) {
				cacheable = false
			}
			continue
		}
		f, err := read(id)
		if err != nil || f.ID != id {
			if err != nil && !os.IsNotExist(err) {
				cacheable = false
			}
			continue
		}
		payload, err := os.Lstat(payloadPath(dir, f.Name))
		if err != nil || !payload.Mode().IsRegular() {
			if err != nil && !os.IsNotExist(err) {
				cacheable = false
			}
			continue
		}
		f.Size = payload.Size()
		rows = append(rows, f)
		ids[id] = true
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Created == rows[j].Created {
			return rows[i].ID > rows[j].ID
		}
		return rows[i].Created > rows[j].Created
	})
	if !slices.Equal(c.rows, rows) {
		c.revision++
	}
	c.ids = ids
	c.valid = cacheable
	c.rows = rows
	return rows, ids, c.revision, nil
}
func cursor(f File) string { return fmt.Sprintf("%016d-%s", f.Created, f.ID) }
func pageResult(rows []File, revision uint64, q url.Values) map[string]any {
	top := ""
	if len(rows) > 0 {
		top = cursor(rows[0])
	}
	total := len(rows)
	covered := total
	var size int64
	for _, f := range rows {
		size += f.Size
	}
	if boundary := q.Get("ceiling"); boundary != "" {
		first := sort.Search(len(rows), func(i int) bool { return cursor(rows[i]) <= boundary })
		covered = len(rows) - first
		if q.Get("batch") == "1" {
			rows = rows[first:]
		}
	}
	query := strings.ToLower(strings.TrimSpace(q.Get("q")))
	exts := map[string]bool{}
	for _, ext := range strings.Fields(q.Get("ext")) {
		exts[ext] = true
	}
	matched := rows
	if query != "" || len(exts) > 0 {
		matched = make([]File, 0)
		for _, f := range rows {
			name := strings.ToLower(f.Name)
			ext := ""
			if dot := strings.LastIndex(name, "."); dot >= 0 {
				ext = name[dot+1:]
			}
			if strings.Contains(name, query) && (len(exts) == 0 || exts[ext] != (q.Get("invert") == "1")) {
				matched = append(matched, f)
			}
		}
	}
	pages := max(1, (len(matched)+9)/10)
	page, _ := strconv.Atoi(q.Get("page"))
	page = min(pages, max(1, page))
	start := (page - 1) * 10
	if before := q.Get("before"); before != "" {
		start = sort.Search(len(matched), func(i int) bool { return cursor(matched[i]) < before })
	}
	end := min(start+10, len(matched))
	next := ""
	if end < len(matched) {
		next = cursor(matched[end-1])
	}
	return map[string]any{"items": matched[start:end], "page": page, "pages": pages, "total": total, "totalBytes": size, "matched": len(matched), "nextBefore": next, "top": top, "covered": covered, "revision": revision}
}
func registerCatalog(mux *http.ServeMux, c *catalog, store string, read func(string) (File, error), reply func(http.ResponseWriter, int, any)) {
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) {
		rows, _, rev, e := c.load(store, read)
		if e != nil {
			http.Error(w, "无法读取文件列表", 500)
			return
		}
		if !r.URL.Query().Has("page") {
			reply(w, 200, rows)
			return
		}
		reply(w, 200, pageResult(rows, rev, r.URL.Query()))
	})
	mux.HandleFunc("POST /api/files/present", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if r.ParseForm() != nil {
			http.Error(w, "请求无效", 400)
			return
		}
		_, ids, _, e := c.load(store, read)
		if e != nil {
			http.Error(w, "无法读取文件列表", 500)
			return
		}
		found := []string{}
		for _, id := range r.PostForm["id"] {
			if ids[id] {
				found = append(found, id)
			}
		}
		reply(w, 200, found)
	})
}
