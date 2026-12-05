package main

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// The parent watch detects replacement of the storage root itself. Poll the
// kernel signals before serving a snapshot; no worker goroutine or timer.
type directoryChanges struct{ parent, tree windows.Handle }

func (d *directoryChanges) close() {
	for _, h := range []windows.Handle{d.parent, d.tree} {
		if h != 0 {
			windows.FindCloseChangeNotification(h)
		}
	}
	*d = directoryChanges{}
}

func (d *directoryChanges) changed(path string) bool {
	if d.parent != 0 {
		state, err := windows.WaitForMultipleObjects([]windows.Handle{d.parent, d.tree}, false, 0)
		if err == nil && state == uint32(windows.WAIT_TIMEOUT) {
			return false
		}
		if err == nil && state == windows.WAIT_OBJECT_0+1 && windows.FindNextChangeNotification(d.tree) == nil {
			return true
		}
		d.close()
	}
	parent, err := windows.FindFirstChangeNotification(filepath.Dir(path), false, windows.FILE_NOTIFY_CHANGE_DIR_NAME)
	if err != nil {
		return true
	}
	tree, err := windows.FindFirstChangeNotification(path, true, windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_SIZE|windows.FILE_NOTIFY_CHANGE_LAST_WRITE|windows.FILE_NOTIFY_CHANGE_ATTRIBUTES|windows.FILE_NOTIFY_CHANGE_SECURITY)
	if err != nil {
		windows.FindCloseChangeNotification(parent)
		return true
	}
	d.parent, d.tree = parent, tree
	return true
}
