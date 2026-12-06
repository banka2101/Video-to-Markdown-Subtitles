package main

import (
	"runtime"
	"syscall"
	"testing"

	"unsafe"
)

func TestHiddenOverlayRendersHoverAndResizeAndCloses(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	previousApp := app
	w := &window{root: t.TempDir(), dpi: 96, fonts: make(map[int]uintptr), settings: preferences{FontSize: 28}, desktopEntries: []caption{{Text: "透明字幕测试：考研数学，函数与积分。"}}}
	app = w
	defer func() {
		app = previousApp
		for _, font := range w.fonts {
			win(gdi, "DeleteObject", font)
		}
	}()
	name := wide("KetingHiddenOverlayTest")
	class := windowClass{proc: syscall.NewCallback(overlayProc), instance: win(kernel, "GetModuleHandleW", 0), name: name}
	class.size = uint32(unsafe.Sizeof(class))
	if win(user, "RegisterClassExW", uintptr(unsafe.Pointer(&class))) == 0 {
		t.Fatal("register overlay test window")
	}
	defer win(user, "UnregisterClassW", uintptr(unsafe.Pointer(name)), class.instance)
	var cursor point
	win(user, "GetCursorPos", uintptr(unsafe.Pointer(&cursor)))
	w.overlay = createControl("KetingHiddenOverlayTest", "", 0x80040000, 0x08080088, cursor.x-30, cursor.y-30, 700, 174, 0, 0)
	if w.overlay == 0 {
		t.Fatal("create hidden overlay")
	}
	defer func() {
		if w.overlay != 0 {
			win(user, "DestroyWindow", w.overlay)
		}
	}()
	w.paintOverlay()
	if !w.overlayLastPaintOK || !w.overlayHover {
		t.Fatal("per-pixel alpha hover render failed")
	}
	win(user, "SetWindowPos", w.overlay, 0, ^uintptr(99999), ^uintptr(99999), 840, 220, 0x14)
	w.overlayRenderKey = ""
	w.paintOverlay()
	if !w.overlayLastPaintOK || w.overlayHover {
		t.Fatal("transparent resized render failed")
	}
	// Releasing over a different button must cancel the captured press.
	win(user, "SendMessageW", w.overlay, 0x201, 0, uintptr(25<<16|770))
	win(user, "SendMessageW", w.overlay, 0x202, 0, uintptr(25<<16|820))
	var cancelled message
	if win(user, "PeekMessageW", uintptr(unsafe.Pointer(&cancelled)), w.overlay, 0x10, 0x10, 1) != 0 {
		t.Fatal("release outside triggered close")
	}
	// Exercise the close button on this invisible, test-owned window only.
	win(user, "SendMessageW", w.overlay, 0x201, 0, uintptr(25<<16|820))
	win(user, "SendMessageW", w.overlay, 0x202, 0, uintptr(25<<16|820))
	var message message
	if win(user, "PeekMessageW", uintptr(unsafe.Pointer(&message)), w.overlay, 0x10, 0x10, 1) == 0 {
		t.Fatal("close button did not post WM_CLOSE")
	}
	win(user, "DispatchMessageW", uintptr(unsafe.Pointer(&message)))
	if w.overlay != 0 {
		t.Fatal("close button did not destroy overlay")
	}
	if win(kernel, "FindResourceW", win(kernel, "GetModuleHandleW", 0), 1, 14) == 0 {
		t.Fatal("EXE group icon resource missing")
	}
}

func TestRollingCaptionsRetainUntilOverflow(t *testing.T) {
	fit := func(s string) int { return min(4, len(s)) }
	base := wrapTail([2]string{}, "abcdef", fit)
	if base != [2]string{"abcd", "ef"} {
		t.Fatal(base)
	}
	for _, draft := range []string{"", "g", "gh"} {
		if got := wrapTail(base, draft, fit); got != [2]string{"abcd", "ef" + draft} {
			t.Fatal(got)
		}
	}
	if got := wrapTail(base, "ghi", fit); got != [2]string{"efgh", "i"} {
		t.Fatal(got)
	}
	if got := wrapTail(base, "xy", fit); got != [2]string{"abcd", "efxy"} {
		t.Fatal(got)
	}
}

func TestStoppedDesktopKeepsExportedSession(t *testing.T) {
	w := window{desktopMode: true, desktopActive: true, desktopStop: make(chan struct{}), desktopOut: make(chan desktopResult, 1), desktopEntries: []caption{{Text: "系统声音转写"}}}
	w.desktopOut <- desktopResult{finished: true}
	w.tickDesktop()
	if w.desktopActive || !w.desktopMode || len(w.captions()) != 1 {
		t.Fatal("ended capture lost transcript or stayed recording")
	}
}
