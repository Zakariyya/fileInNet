package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var invalidDiskChar = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
var deviceFilename = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|(?:COM|LPT)[1-9¹²³]) *(?:\.|$)`)

func diskName(name string) string {
	name = strings.TrimRight(invalidDiskChar.ReplaceAllString(name, "_"), " .")
	if name == "" || deviceFilename.MatchString(name) {
		return "_" + name
	}
	return name
}

// The payload lives in its own directory so even a file called meta.json keeps its name.
func payloadPath(dir, name string) string { return filepath.Join(dir, "files", diskName(name)) }

// A completed upload becomes visible at the directory rename, after its payload
// is closed and its metadata has been written. Both upload routes use it.
func publishFile(store, staging string, f File) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(staging, "meta.json"), b, 0600); err != nil {
		return err
	}
	return os.Rename(staging, filepath.Join(store, f.ID))
}

func migrateStorage(store string) error {
	entries, err := os.ReadDir(store)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".parts-") && validID.MatchString(strings.TrimPrefix(entry.Name(), ".parts-")) {
			// The previous instance has stopped. Only unfinished session directories use this name.
			if err := os.RemoveAll(filepath.Join(store, entry.Name())); err != nil {
				return err
			}
			continue
		}
		if !entry.IsDir() || !validID.MatchString(entry.Name()) {
			continue
		}
		dir := filepath.Join(store, entry.Name())
		old := filepath.Join(dir, "content")
		info, err := os.Lstat(old)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("旧副本不是普通文件：%s", old)
		}
		b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			return err
		}
		var f File
		if err = json.Unmarshal(b, &f); err != nil {
			return err
		}
		dst := payloadPath(dir, f.Name)
		if _, err = os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("无法迁移，共享副本的目标路径已占用或不可访问：%s", dst)
		}
		folder := filepath.Dir(dst)
		if err = os.Mkdir(folder, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		fi, err := os.Lstat(folder)
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return fmt.Errorf("存储子目录无效：%s", folder)
		}
		if err = os.Rename(old, dst); err != nil {
			return err
		}
	}
	return nil
}
