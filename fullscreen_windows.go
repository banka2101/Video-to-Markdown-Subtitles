package main

import (
	"fmt"
	"time"
	"unsafe"
)

func timestampDuration(seconds float64) string {
	return timestamp(time.Duration(seconds*float64(time.Second)), false)
}

type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}

func (w *window) toggleFullscreen() {
	if w.media == "" || w.desktopMode {
		return
	}
	w.closePlayerMenu()
	w.fullscreen = !w.fullscreen
	w.subtitleDirty = true
	w.controlsVisible = true
	w.lastMotion = time.Now()
	if w.fullscreen {
		win(user, "GetWindowRect", w.hwnd, uintptr(unsafe.Pointer(&w.restoreRect)))
		w.restoreStyle = win(user, "GetWindowLongPtrW", w.hwnd, ^uintptr(15))
		monitor := win(user, "MonitorFromWindow", w.hwnd, 2)
		info := monitorInfo{size: 40}
		if win(user, "GetMonitorInfoW", monitor, uintptr(unsafe.Pointer(&info))) == 0 {
			w.fullscreen = false
			return
		}
		win(user, "SetWindowLongPtrW", w.hwnd, ^uintptr(15), w.restoreStyle & ^uintptr(0x00CF0000))
		r := info.monitor
		win(user, "SetWindowPos", w.hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0x30)
	} else {
		win(user, "SetWindowLongPtrW", w.hwnd, ^uintptr(15), w.restoreStyle)
		r := w.restoreRect
		win(user, "SetWindowPos", w.hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0x30)
	}
	if w.web != nil {
		w.web.send()
	}
}

func (w *window) tickFullscreenControls() {
	if !w.fullscreen {
		return
	}
	var p point
	var r rect
	win(user, "GetCursorPos", uintptr(unsafe.Pointer(&p)))
	win(user, "GetWindowRect", w.hwnd, uintptr(unsafe.Pointer(&r)))
	if p != w.lastCursor {
		w.lastCursor = p
		w.lastMotion = time.Now()
	}
	visible := time.Since(w.lastMotion) < 2*time.Second || (p.x >= r.left && p.x < r.right && p.y >= r.bottom-max(w.controlHeight, w.scale(58)) && p.y < r.bottom)
	if visible != w.controlsVisible {
		w.controlsVisible = visible
		if w.web != nil {
			w.web.moveVideo()
		}
	}
}

func (w *window) resumeWhenReady() {
	if w.player == nil || w.desktopMode || w.failed || w.length <= 0 {
		return
	}
	offset := max(int(w.pos)/chunkSeconds*chunkSeconds, 0)
	_, ready := w.entries[offset]
	if ready && w.waiting {
		w.waiting = false
		_ = w.player.cmd("set", "pause", "no")
	} else if !ready && (w.waiting || w.player.property("pause") == "no") {
		w.waiting = true
		_ = w.player.cmd("set", "pause", "yes")
		w.status = fmt.Sprintf("正在准备 %s 附近的字幕…", timestampDuration(w.pos))
	}
}
