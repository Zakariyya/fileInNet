package main

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const trayMessage = 0x8001
const exitMenuID = 101
const statusMenuID = 102

var shell = syscall.NewLazyDLL("shell32.dll")
var notify = shell.NewProc("Shell_NotifyIconW")
var defaultWindowProc = user.NewProc("DefWindowProcW")

// All tray state is owned by the locked Windows UI thread.
var tray struct {
	openButton                      uintptr
	hideAt                          time.Time
	icon, largeIcon, taskbarCreated uintptr
	url                             string
	registered, hideOnReady         bool
}

// NOTIFYICONDATAW as used by the Windows shell.
type notificationIcon struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}

func trayCommand(hwnd, command uintptr) bool {
	data := notificationIcon{Window: hwnd, ID: 1, Flags: 7, Callback: trayMessage, Icon: tray.icon}
	data.Size = uint32(unsafe.Sizeof(data))
	tip, _ := syscall.UTF16FromString("近传 · 双击打开文件工作台")
	copy(data.Tip[:], tip)
	ok, _, _ := notify.Call(command, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func loadAppIcons() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	count, _, _ := shell.NewProc("ExtractIconExW").Call(ptr(exe), 0, uintptr(unsafe.Pointer(&tray.largeIcon)), uintptr(unsafe.Pointer(&tray.icon)), 1)
	if count == 0 || count == 0xffffffff || tray.icon == 0 || tray.largeIcon == 0 {
		return fmt.Errorf("无法加载近传图标")
	}
	tray.taskbarCreated, _, _ = user.NewProc("RegisterWindowMessageW").Call(ptr("TaskbarCreated"))
	return nil
}

func openWorkspace(hwnd uintptr) {
	if tray.url == "" {
		return
	}
	result, _, _ := shell.NewProc("ShellExecuteW").Call(hwnd, ptr("open"), ptr(tray.url), 0, 0, 1)
	if result <= 32 {
		user.NewProc("MessageBoxW").Call(hwnd, ptr("请在浏览器打开 "+tray.url), ptr("近传"), 0)
	}
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	user.NewProc("AppendMenuW").Call(menu, 0, statusMenuID, ptr("查看运行状态"))
	user.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)
	user.NewProc("AppendMenuW").Call(menu, 0, exitMenuID, ptr("退出近传"))
	var cursor struct{ X, Y int32 }
	user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cursor)))
	user.NewProc("SetForegroundWindow").Call(hwnd)
	user.NewProc("TrackPopupMenu").Call(menu, 2, uintptr(cursor.X), uintptr(cursor.Y), 0, hwnd, 0)
	user.NewProc("PostMessageW").Call(hwnd, 0, 0, 0)
}

func statusProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x138: // WM_CTLCOLORSTATIC
		return staticColors(w, l)
	case 0x2b: // WM_DRAWITEM
		if l != 0 {
			draw := (*buttonDraw)(unsafe.Pointer(l))
			if draw.controlType == 4 {
				drawWorkspaceButton(draw)
				return 1
			}
		}
	case 0x10: // WM_CLOSE
		if tray.registered {
			user.NewProc("ShowWindow").Call(hwnd, 0)
		} else {
			tray.hideOnReady = true
		}
		return 0
	case trayMessage:
		switch l {
		case 0x203:
			openWorkspace(hwnd) // WM_LBUTTONDBLCLK
		case 0x205:
			showTrayMenu(hwnd) // WM_RBUTTONUP
		}
		return 0
	case 0x111: // WM_COMMAND from the ready button or tray menu
		if l != 0 && l == tray.openButton && w>>16 == 0 {
			openWorkspace(hwnd)
			return 0
		}
		if w == statusMenuID && l == 0 {
			tray.hideAt = time.Time{}
			user.NewProc("ShowWindow").Call(hwnd, 9)
			user.NewProc("SetForegroundWindow").Call(hwnd)
			return 0
		}
		if w == exitMenuID && l == 0 {
			user.NewProc("DestroyWindow").Call(hwnd)
			return 0
		}
	case tray.taskbarCreated:
		if tray.taskbarCreated != 0 && tray.url != "" {
			tray.registered = trayCommand(hwnd, 0)
			if !tray.registered {
				user.NewProc("ShowWindow").Call(hwnd, 5)
			}
			return 0
		}
	}
	result, _, _ := defaultWindowProc.Call(hwnd, msg, w, l)
	return result
}
