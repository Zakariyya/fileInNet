package main

import (
	"syscall"
	"unsafe"
)

var gdi = syscall.NewLazyDLL("gdi32.dll")
var panelTitle, panelValue, panelPercent uintptr

func statusFont(height, weight int, face string) uintptr {
	font, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, ptr(face))
	return font
}

func setFont(control, font uintptr) {
	if font != 0 {
		user.NewProc("SendMessageW").Call(control, 0x30, font, 1)
	}
}

func staticColors(dc, control uintptr) uintptr {
	color := uintptr(0x70695e)
	if control == panelTitle {
		color = 0x302a1b
	}
	if control == panelValue || control == panelPercent {
		color = 0x526b12
	}
	gdi.NewProc("SetTextColor").Call(dc, color)
	gdi.NewProc("SetBkColor").Call(dc, 0xffffff)
	brush, _, _ := gdi.NewProc("GetStockObject").Call(0)
	return brush
}

type winRect struct{ left, top, right, bottom int32 }
type buttonDraw struct {
	controlType, id, itemID, action, state uint32
	hwnd, dc                               uintptr
	bounds                                 winRect
	data                                   uintptr
}

func drawWorkspaceButton(draw *buttonDraw) {
	const bsSelected = 1
	r := draw.bounds
	color := uintptr(0x597514)
	if draw.state&bsSelected != 0 {
		color = 0x43590d
	}
	brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(color)
	oldBrush, _, _ := gdi.NewProc("SelectObject").Call(draw.dc, brush)
	pen, _, _ := gdi.NewProc("GetStockObject").Call(8) // NULL_PEN
	oldPen, _, _ := gdi.NewProc("SelectObject").Call(draw.dc, pen)
	gdi.NewProc("RoundRect").Call(draw.dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), 12, 12)
	gdi.NewProc("SelectObject").Call(draw.dc, oldPen)
	gdi.NewProc("SelectObject").Call(draw.dc, oldBrush)
	gdi.NewProc("DeleteObject").Call(brush)
	gdi.NewProc("SetBkMode").Call(draw.dc, 1)
	gdi.NewProc("SetTextColor").Call(draw.dc, 0xffffff)
	font, _, _ := user.NewProc("SendMessageW").Call(draw.hwnd, 0x31, 0, 0)
	oldFont, _, _ := gdi.NewProc("SelectObject").Call(draw.dc, font)
	user.NewProc("DrawTextW").Call(draw.dc, ptr("打开文件工作台"), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x25)
	gdi.NewProc("SelectObject").Call(draw.dc, oldFont)
	if draw.state&0x10 != 0 {
		r.left += 4
		r.top += 4
		r.right -= 4
		r.bottom -= 4
		user.NewProc("DrawFocusRect").Call(draw.dc, uintptr(unsafe.Pointer(&r)))
	}
}
