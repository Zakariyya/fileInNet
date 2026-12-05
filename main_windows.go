package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var user = syscall.NewLazyDLL("user32.dll")
var closeH = kernel.NewProc("CloseHandle")
var wait = kernel.NewProc("WaitForSingleObject")

const prefix = "Global\\Jinchuan.FileInNet.79c684ca."

func ptr(s string) uintptr { p, _ := syscall.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }

type message struct {
	hwnd    uintptr
	msg     uint32
	w, l    uintptr
	t       uint32
	x, y    int32
	private uint32
}

func pump() {
	var m message
	for {
		ok, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
		if ok == 0 {
			return
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
}
func window(class, title string, style uintptr, x, y, w, h int, parent uintptr) uintptr {
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	v, _, _ := user.NewProc("CreateWindowExW").Call(0, ptr(class), ptr(title), style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, 0, instance, 0)
	return v
}

func statusWindow() (uintptr, error) {
	// WNDCLASSW with the system default procedure handles caption hit testing,
	// moving, minimizing, and closing through the native window manager.
	type windowClass struct {
		style                              uint32
		procedure                          uintptr
		classExtra, windowExtra            int32
		instance, icon, cursor, background uintptr
		menu, name                         *uint16
	}
	const className = "JinchuanStatusWindow"
	name, _ := syscall.UTF16PtrFromString(className)
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	class := windowClass{procedure: syscall.NewCallback(statusProc), icon: tray.largeIcon, instance: instance, cursor: cursor, background: 6, name: name}
	atom, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		return 0, err
	}
	win := window(className, "近传 · 局域网文件共享", 0x10ca0000, 280, 230, 464, 272, 0)
	if win == 0 {
		return 0, fmt.Errorf("无法创建状态窗口")
	}
	return win, nil
}
func ipAddress() string {
	if ip := os.Getenv("LAN_IP"); net.ParseIP(ip).To4() != nil {
		return ip
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		n := strings.ToLower(i.Name)
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || strings.Contains(n, "vpn") || strings.Contains(n, "virtual") || strings.Contains(n, "vethernet") || strings.Contains(n, "vmware") {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			ip, _, _ := net.ParseCIDR(a.String())
			if ip.To4() != nil && !ip.IsLinkLocalUnicast() {
				return ip.String()
			}
		}
	}
	return ""
}

// A wildcard bind on Windows can succeed alongside a listener bound to one IP.
// Check the system listener tables before reserving the port exclusively.
func listenPort(port int) (net.Listener, error) {
	table := syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	for _, family := range []struct{ af, row, offset int }{{2, 24, 8}, {23, 56, 20}} {
		var size uint32 = 8192
		for {
			buf := make([]byte, size)
			rc, _, _ := table.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family.af), 3, 0)
			if rc == 122 {
				continue
			}
			if rc != 0 {
				return nil, syscall.Errno(rc)
			}
			count := int(binary.LittleEndian.Uint32(buf))
			for i := 0; i < count; i++ {
				offset := 4 + i*family.row + family.offset
				if int(binary.BigEndian.Uint16(buf[offset:])) == port {
					return nil, syscall.Errno(10048)
				}
			}
			break
		}
	}
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var inner error
		err := raw.Control(func(fd uintptr) { inner = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, -5, 1) })
		if err != nil {
			return err
		}
		return inner
	}}
	return config.Listen(context.Background(), "tcp4", fmt.Sprintf("0.0.0.0:%d", port))
}
func choosePort(port int, bind func(int) (net.Listener, error), progress func(int, string), delay func()) (net.Listener, int, error) {
	var e error
	var listener net.Listener
	used := map[int]bool{}
	for attempt := 0; attempt <= 10; attempt++ {
		if attempt > 0 {
			for {
				port = 10000 + rand.IntN(55000)
				if !used[port] {
					break
				}
			}
		}
		used[port] = true
		progress(25+attempt*6, fmt.Sprintf("正在监听端口 %d　·　重试 %d / 10", port, attempt))
		listener, e = bind(port)
		if e == nil {
			break
		}
		if !errors.Is(e, syscall.Errno(10048)) && !errors.Is(e, syscall.Errno(10013)) {
			return nil, port, e
		}
		delay()
	}
	return listener, port, e
}
func main() {
	runtime.LockOSThread()
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControls").Call()
	if err := loadAppIcons(); err != nil {
		user.NewProc("MessageBoxW").Call(0, ptr(err.Error()), ptr("近传启动失败"), 0x10)
		return
	}
	defer user.NewProc("DestroyIcon").Call(tray.icon)
	defer user.NewProc("DestroyIcon").Call(tray.largeIcon)
	win, err := statusWindow()
	if err != nil {
		user.NewProc("MessageBoxW").Call(0, ptr(err.Error()), ptr("近传启动失败"), 0x10)
		return
	}
	user.NewProc("SendMessageW").Call(win, 0x80, 0, tray.icon)
	logo := window("STATIC", "", 0x50000003, 26, 22, 32, 32, win)
	user.NewProc("SendMessageW").Call(logo, 0x170, tray.largeIcon, 0)
	panelTitle = window("STATIC", "正在启动近传", 0x50000000, 72, 16, 350, 32, win)
	label := window("STATIC", "正在准备共享服务…", 0x50000000, 72, 52, 355, 24, win)
	section := window("STATIC", "启动进度", 0x50000000, 26, 98, 160, 22, win)
	panelPercent = window("STATIC", "", 0x50000002, 341, 98, 81, 22, win)
	bar := window("msctls_progress32", "", 0x50000001, 26, 134, 396, 10, win)
	if bar == 0 {
		user.NewProc("MessageBoxW").Call(win, ptr("无法创建启动进度条"), ptr("近传启动失败"), 0x10)
		return
	}
	user.NewProc("SendMessageW").Call(bar, 0x409, 0, 0x597514)
	user.NewProc("SendMessageW").Call(bar, 0x2001, 0, 0xe9f1eb)
	titleFont := statusFont(24, 650, "Microsoft YaHei UI")
	font := statusFont(15, 400, "Microsoft YaHei UI")
	addressFont := statusFont(19, 500, "Consolas")
	for _, f := range []uintptr{titleFont, font, addressFont} {
		if f != 0 {
			defer gdi.NewProc("DeleteObject").Call(f)
		}
	}
	setFont(panelTitle, titleFont)
	setFont(label, font)
	setFont(section, font)
	setFont(panelPercent, font)
	panelValue = window("STATIC", "", 0x40000000, 26, 123, 396, 28, win)
	setFont(panelValue, addressFont)
	progress := func(n int, s string) {
		user.NewProc("SetWindowTextW").Call(label, ptr(s))
		user.NewProc("SetWindowTextW").Call(panelPercent, ptr(fmt.Sprintf("%d%%", n)))
		user.NewProc("SendMessageW").Call(bar, 0x402, uintptr(n), 0)
		pump()
	}
	// Keep fast startup stages visible while continuing to dispatch window input.
	var nextStage time.Time
	waitForPaint := func() {
		for time.Now().Before(nextStage) && !tray.hideOnReady {
			pump()
			time.Sleep(12 * time.Millisecond)
		}
	}
	startupProgress := func(n int, s string) {
		waitForPaint()
		progress(n, s)
		user.NewProc("UpdateWindow").Call(bar)
		nextStage = time.Now().Add(240 * time.Millisecond)
	}
	fail := func(s string) { user.NewProc("MessageBoxW").Call(win, ptr(s), ptr("近传启动失败"), 0x10) }
	startupProgress(5, "正在检查已运行的近传实例…")
	gate, _, _ := kernel.NewProc("CreateMutexW").Call(0, 0, ptr(prefix+"Startup"))
	if gate == 0 {
		fail("无法获取本机启动锁")
		return
	}
	defer closeH.Call(gate)
	locked, _, _ := wait.Call(gate, 25000)
	if locked != 0 && locked != 128 {
		fail("等待其他实例启动超时")
		return
	}
	haveLock := true
	defer func() {
		if haveLock {
			kernel.NewProc("ReleaseMutex").Call(gate)
		}
	}()
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	store := filepath.Join(dir, "storage")
	if e := os.MkdirAll(store, 0700); e != nil {
		fail(e.Error())
		return
	}
	cache, e := os.UserCacheDir()
	if e != nil {
		fail(e.Error())
		return
	}
	cache = filepath.Join(cache, "Jinchuan")
	if e = os.MkdirAll(cache, 0700); e != nil {
		fail(e.Error())
		return
	}
	portFile := filepath.Join(cache, "instance-port")
	port := 8787
	old, _, openErr := kernel.NewProc("OpenEventW").Call(2, 0, ptr(prefix+"Stop"))
	if old == 0 && openErr != syscall.ERROR_FILE_NOT_FOUND {
		fail("无法访问已有实例：" + openErr.Error())
		return
	}
	if old != 0 {
		if b, e := os.ReadFile(portFile); e == nil {
			if p, e := strconv.Atoi(string(b)); e == nil && p > 0 && p <= 65535 {
				port = p
			}
		}
		startupProgress(15, "正在关闭上一次运行的近传…")
		kernel.NewProc("SetEvent").Call(old)
		closeH.Call(old)
		deadline := time.Now().Add(15 * time.Second)
		for {
			h, _, _ := kernel.NewProc("OpenEventW").Call(2, 0, ptr(prefix+"Stop"))
			if h == 0 {
				break
			}
			closeH.Call(h)
			if time.Now().After(deadline) {
				fail("旧实例未能及时退出，请稍后重试")
				return
			}
			pump()
			time.Sleep(50 * time.Millisecond)
		}
	}
	startupProgress(20, "正在检查共享文件…")
	if err := migrateStorage(store); err != nil {
		fail("迁移共享文件失败：" + err.Error())
		return
	}
	listener, port, e := choosePort(port, listenPort, startupProgress, func() { time.Sleep(180 * time.Millisecond) })
	if e != nil {
		fail("初始端口和十次重试均不可用。请释放端口后再启动。")
		return
	}
	defer listener.Close()
	stop, _, _ := kernel.NewProc("CreateEventW").Call(0, 1, 0, ptr(prefix+"Stop"))
	if stop == 0 {
		fail("无法建立实例标识")
		return
	}
	defer closeH.Call(stop)
	if e = os.WriteFile(portFile, []byte(strconv.Itoa(port)), 0600); e != nil {
		fail(e.Error())
		return
	}
	ip := ipAddress()
	handler, closeCatalog := app(store, ip, port)
	defer closeCatalog()
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	local := fmt.Sprintf("http://127.0.0.1:%d/", port)
	startupProgress(95, "正在连接系统托盘…")
	tray.url = local
	tray.registered = trayCommand(win, 0)
	if !tray.registered {
		fail("无法创建系统托盘图标，请重启近传")
		return
	}
	defer trayCommand(win, 2)
	startupProgress(100, "共享服务已就绪")
	waitForPaint()
	user.NewProc("ShowWindow").Call(bar, 0)
	user.NewProc("ShowWindow").Call(panelPercent, 0)
	user.NewProc("SetWindowTextW").Call(panelTitle, ptr("文件共享已启动"))
	user.NewProc("SetWindowTextW").Call(label, ptr("关闭窗口后，近传会继续在托盘运行。"))
	user.NewProc("SetWindowTextW").Call(section, ptr("本机访问地址"))
	user.NewProc("SetWindowTextW").Call(panelValue, ptr(local))
	user.NewProc("ShowWindow").Call(panelValue, 5)
	tray.openButton = window("BUTTON", "打开文件工作台", 0x5001000b, 26, 168, 396, 42, win)
	if tray.openButton == 0 {
		fail("无法创建工作台按钮")
		return
	}
	if font != 0 {
		user.NewProc("SendMessageW").Call(tray.openButton, 0x30, font, 1)
	}
	if tray.hideOnReady {
		user.NewProc("ShowWindow").Call(win, 0)
	} else {
		tray.hideAt = time.Now().Add(4 * time.Second)
	}
	kernel.NewProc("ReleaseMutex").Call(gate)
	haveLock = false
	for {
		pump()
		if !tray.hideAt.IsZero() && time.Now().After(tray.hideAt) {
			tray.hideAt = time.Time{}
			if tray.registered {
				user.NewProc("ShowWindow").Call(win, 0)
			}
		}
		alive, _, _ := user.NewProc("IsWindow").Call(win)
		signal, _, _ := wait.Call(stop, 80)
		if alive == 0 || signal == 0 {
			break
		}
		select {
		case err := <-done:
			fail(err.Error())
			return
		default:
		}
	}
	progress(100, "正在停止服务…")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
	srv.Close()
}
