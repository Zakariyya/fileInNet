package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzLegacyMigration(f *testing.F) {
	for _, s := range []string{"content", "meta.json", "lecture.mp4", "图 像.png", "NUL.txt"} {
		f.Add(s, []byte("independent copy"))
	}
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		name = diskName(name)
		if !utf8.ValidString(name) || len(name) > 60 || len(data) > 1024 {
			return
		}
		store := t.TempDir()
		var paths []string
		for i := 0; i < 2; i++ {
			id := fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
			dir := filepath.Join(store, id)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			meta, _ := json.Marshal(File{ID: id, Name: name})
			if err := os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "content"), data, 0600); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, payloadPath(dir, name))
		}
		for range 2 {
			if err := migrateStorage(store); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Remove(paths[0]); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(paths[1])
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal("migration changed independent copy", err)
		}
	})
}

func FuzzCursorTraversal(f *testing.F) {
	for _, n := range []uint8{0, 1, 9, 10, 11, 20, 31, 255} {
		f.Add(n, uint8(7), true)
	}
	f.Fuzz(func(t *testing.T, n, offset uint8, filtered bool) {
		rows := make([]File, int(n))
		var want, got []File
		for i := range rows {
			value := len(rows) - i
			rows[i] = File{ID: fmt.Sprintf("%036d", value), Created: int64(value / 4), Size: 2, Name: []string{"a.JPG", "b.mp4"}[value%2]}
		}
		q := url.Values{"batch": {"1"}}
		start := int(offset) % (len(rows) + 1)
		if start < len(rows) {
			q.Set("ceiling", cursor(rows[start]))
		} else {
			q.Set("ceiling", "0")
		}
		if filtered {
			q.Set("ext", "jpg")
		}
		for _, r := range rows[start:] {
			if !filtered || r.Name == "a.JPG" {
				want = append(want, r)
			}
		}
		for {
			result := pageResult(rows, 1, q)
			if result["total"] != len(rows) || result["totalBytes"] != int64(2*len(rows)) || result["matched"] != len(want) {
				t.Fatal("inconsistent library or filter totals")
			}
			page := result["items"].([]File)
			if len(page) > 10 || len(got)+len(page) > len(want) {
				t.Fatal("unbounded or overlapping pages")
			}
			got = append(got, page...)
			next := result["nextBefore"].(string)
			if next == "" {
				break
			}
			if len(page) == 0 || next != cursor(page[len(page)-1]) {
				t.Fatal("invalid next cursor")
			}
			q.Set("before", next)
		}
		if !slices.Equal(got, want) {
			t.Fatal("cursor traversal differs from reference filter")
		}
	})
}

func FuzzDiskName(f *testing.F) {
	for _, s := range []string{"", "a.mp4", "NUL.txt", "COM¹.", "a/b", "meta.json", "..", "平板 视频.mov"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := diskName(s)
		if n == "" || n != diskName(n) || invalidDiskChar.MatchString(n) || deviceFilename.MatchString(n) || strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ") {
			t.Fatalf("invalid disk name for %q: %q", s, n)
		}
	})
}

// Generate external edits independently of the HTTP mutation handlers. Query
// immediately after each edit, including replacement with the same timestamp.
func FuzzExternalEdits(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 2, 0, 1, 6, 1})
	f.Fuzz(func(t *testing.T, ops []byte) {
		root := filepath.Join(t.TempDir(), "storage")
		must := func(e error) {
			t.Helper()
			if e != nil {
				t.Fatal(e)
			}
		}
		must(os.Mkdir(root, 0700))
		id := "00000000-0000-4000-8000-000000000001"
		dir := filepath.Join(root, id)
		file := File{ID: id, Name: "alpha.txt", Device: "A"}
		meta := filepath.Join(dir, "meta.json")
		payload := payloadPath(dir, file.Name)
		writeMeta := func() { b, e := json.Marshal(file); must(e); must(os.WriteFile(meta, b, 0600)) }
		read := func(id string) (v File, e error) {
			b, e := os.ReadFile(meta)
			if e == nil {
				e = json.Unmarshal(b, &v)
			}
			return
		}
		var c catalog
		defer c.changes.close()
		var previous []File
		var rev uint64
		published := false
		for _, op := range ops[:min(len(ops), 40)] {
			switch op % 7 {
			case 0:
				must(os.RemoveAll(dir))
				published = false
			case 1:
				must(os.MkdirAll(filepath.Join(dir, "files"), 0700))
				writeMeta()
				must(os.WriteFile(payload, []byte("x"), 0600))
				file.Size = 1
				published = true
			case 2:
				if published {
					must(os.Remove(payload))
					published = false
				}
			case 3:
				if published {
					must(os.Truncate(payload, 9))
					file.Size = 9
				}
			case 4:
				if published {
					info, e := os.Stat(meta)
					must(e)
					if file.Device == "A" {
						file.Device = "B"
					} else {
						file.Device = "A"
					}
					writeMeta()
					must(os.Chtimes(meta, info.ModTime(), info.ModTime()))
				}
			case 5: // Repeat the query with no disk change.
			case 6:
				must(os.Rename(root, root+"-old"))
				must(os.Mkdir(root, 0700))
				must(os.RemoveAll(root + "-old"))
				published = false
			}
			rows, ids, r, e := c.load(root, read)
			must(e)
			var want []File
			if published {
				want = []File{file}
			}
			if !slices.Equal(want, previous) {
				rev++
			}
			if !slices.Equal(rows, want) || ids[id] != published || r != rev {
				t.Fatalf("operation %d: rows=%v rev=%d expected=%v rev=%d", op, rows, r, want, rev)
			}
			previous = want
		}
	})
}
