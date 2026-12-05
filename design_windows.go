package main

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"unsafe"
)

func color(hex uint32) uintptr { return uintptr((hex&0xff0000)>>16 | hex&0xff00 | (hex&0xff)<<16) }

var primaryText = color(0xffffff)

func (w *window) resize() {
	var r rect
	win(user, "GetClientRect", w.hwnd, uintptr(unsafe.Pointer(&r)))
	w.width, w.height = r.right, r.bottom
	if w.web != nil {
		w.web.resize()
	}
}

func (w *window) font(size int32, bold bool) uintptr {
	key, weight := int(size), uintptr(400)
	if bold {
		key, weight = -key, 700
	}
	if w.fonts[key] == 0 {
		family := wide("Microsoft YaHei UI")
		w.fonts[key] = win(gdi, "CreateFontW", uintptr(-w.scale(size)), 0, 0, 0, weight, 0, 0, 0,
			1, 0, 0, 4, 0, uintptr(unsafe.Pointer(family)))
	}
	return w.fonts[key]
}

func (w *window) write(dc uintptr, label string, bounds rect, size int32, bold bool, fg uintptr, flags uintptr) {
	font := w.font(size, bold)
	previous := win(gdi, "SelectObject", dc, font)
	win(gdi, "SetBkMode", dc, 1)
	win(gdi, "SetTextColor", dc, fg)
	label16 := wide(label)
	win(user, "DrawTextW", dc, uintptr(unsafe.Pointer(label16)), ^uintptr(0), uintptr(unsafe.Pointer(&bounds)), flags|0x800)
	win(gdi, "SelectObject", dc, previous)
}

func fill(dc uintptr, r rect, background uintptr) {
	brush := win(gdi, "CreateSolidBrush", background)
	win(user, "FillRect", dc, uintptr(unsafe.Pointer(&r)), brush)
	win(gdi, "DeleteObject", brush)
}

// DXGI reports adapters independently of which monitor is connected to them.
func gpuNames() []string {
	dxgi := syscall.NewLazyDLL("dxgi.dll")
	create := dxgi.NewProc("CreateDXGIFactory1")
	if create.Find() != nil {
		return nil
	}
	iid := syscall.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba,
		Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory *comObject
	r, _, _ := create.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(r) < 0 || factory == nil {
		return nil
	}
	defer factory.call(2)
	type adapterDesc struct {
		name                                    [128]uint16
		vendor, device, subsystem, revision     uint32
		videoMemory, systemMemory, sharedMemory uintptr
		luid                                    [2]uint32
		flags                                   uint32
	}
	var names []string
	for index := uintptr(0); index < 64; index++ {
		var adapter *comObject
		if int32(factory.call(12, index, uintptr(unsafe.Pointer(&adapter)))) < 0 || adapter == nil {
			break
		}
		var d adapterDesc
		result := adapter.call(10, uintptr(unsafe.Pointer(&d)))
		adapter.call(2)
		if int32(result) < 0 || d.flags&2 != 0 {
			continue
		}
		name := strings.TrimSpace(syscall.UTF16ToString(d.name[:]))
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

type comObject struct{ vtable *[128]uintptr }

//go:uintptrescapes
func (o *comObject) call(method int, parameters ...uintptr) uintptr {
	args := append([]uintptr{uintptr(unsafe.Pointer(o))}, parameters...)
	result, _, _ := syscall.SyscallN(o.vtable[method], args...)
	return result
}

func messageError(msg string) {
	text, title := wide(msg), wide("课听 · Video to Markdown")
	win(user, "MessageBoxW", 0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}

func gpuReport() string {
	names := gpuNames()
	if len(names) == 0 {
		return "没有检测到 DXGI 硬件显卡"
	}
	return fmt.Sprintf("检测到 %d 个 DXGI 硬件适配器：%s", len(names), strings.Join(names, " / "))
}
