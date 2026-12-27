package main

import (
	"time"
	"unsafe"
)

func (w *window) startDesktop() {
	if w.player != nil {
		_ = w.player.cmd("set", "pause", "yes")
	}
	win(user, "ShowWindow", w.video, 0)
	if w.cancel != nil {
		w.cancel()
	}
	w.generation++
	w.pos, w.length = 0, 0
	w.desktopMode, w.desktopActive, w.desktopPending = true, true, true
	w.desktopEntries = nil
	w.desktopDraft = ""
	w.roll = captionRoll{}
	w.overlayRenderKey = ""
	w.desktopStop = make(chan struct{})
	w.desktopOut = make(chan desktopResult, 64)
	w.media = "系统声音 " + time.Now().Format("2006-01-02 15-04-05") + ".wav"
	w.status = "正在连接默认声音输出…"
	width := w.scale(700)
	screenWidth, screenHeight := int32(win(user, "GetSystemMetrics", 0)), int32(win(user, "GetSystemMetrics", 1))
	width = min(width, screenWidth-w.scale(36))
	x, y, height := (screenWidth-width)/2, max(w.scale(14), screenHeight-w.scale(235)), w.scale(174)
	if bounds := w.settings.OverlayBounds; bounds[2] >= 300 && bounds[3] >= 100 {
		width = max(w.scale(300), min(bounds[2], screenWidth))
		height = max(w.scale(100), min(bounds[3], screenHeight))
		x = max(0, min(bounds[0], screenWidth-width))
		y = max(0, min(bounds[1], screenHeight-height))
	}
	w.overlay = createControl("QwenSubtitleOverlay", "课听 · 系统字幕",
		0x80040000, 0x08080088,
		x, y, width, height, 0, 0)
	if w.overlay != 0 {
		win(user, "SetTimer", w.overlay, 1, 40, 0)
		w.paintOverlay()
		win(user, "ShowWindow", w.overlay, 4)
	}
}

func (w *window) stopDesktop() {
	if !w.desktopActive || w.desktopStopping {
		return
	}
	w.desktopStopping = true
	close(w.desktopStop)
	w.status = "正在结束系统字幕…"
}

func (w *window) tickDesktop() {
	if !w.desktopActive {
		return
	}
	if w.desktopPending && !w.busy && !w.preparing {
		w.desktopPending = false
		notify := func() {
			if w.hwnd != 0 {
				win(user, "PostMessageW", w.hwnd, 0x8004, 0, 0)
			}
		}
		go transcribeDesktopNotify(w.root, w.model, w.desktopStop, w.desktopOut, notify)
		if !w.desktopStopping {
			w.status = "正在准备系统字幕…"
		}
	}
	updated := false
	for {
		select {
		case result := <-w.desktopOut:
			if result.finished {
				if !w.desktopStopping {
					close(w.desktopStop)
				}
				w.desktopActive, w.desktopStopping = false, false
				w.status = "系统字幕已停止，可以导出"
				if result.err != nil {
					w.status = result.err.Error()
				}
				if w.overlay != 0 {
					win(user, "DestroyWindow", w.overlay)
				}
				return
			}
			if result.partial {
				w.desktopDraft = result.entry.Text
			} else {
				w.desktopDraft = ""
				if result.entry.Text != "" {
					w.desktopEntries = append(w.desktopEntries, result.entry)
				}
			}
			updated = true
		default:
			goto drained
		}
	}
drained:
	if updated && w.overlay != 0 {
		w.paintOverlay()
	}
	if w.desktopActive && !w.desktopStopping {
		w.status = "系统声音 · " + engineDescription()
	}
}

func overlayProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	w := app
	switch msg {
	case 0x83: // WM_NCCALCSIZE: keep resize semantics without a system frame.
		return 0
	case 0x86: // WM_NCACTIVATE
		return 1
	case 0x000F: // WM_PAINT
		var p paint
		win(user, "BeginPaint", hwnd, uintptr(unsafe.Pointer(&p)))
		win(user, "EndPaint", hwnd, uintptr(unsafe.Pointer(&p)))
		w.paintOverlay()
		return 0
	case 0x113, 0x5:
		w.paintOverlay()
		return 0
	case 0x232: // WM_EXITSIZEMOVE
		var r rect
		win(user, "GetWindowRect", hwnd, uintptr(unsafe.Pointer(&r)))
		w.settings.OverlayBounds = [4]int32{r.left, r.top, r.right - r.left, r.bottom - r.top}
		_ = savePreferences(w.root, w.settings)
		w.overlayRenderKey = ""
		w.paintOverlay()
		return 0
	case 0x20A: // WM_MOUSEWHEEL
		delta := int16(wp >> 16)
		if delta > 0 {
			w.adjustOverlayFont(2)
		} else {
			w.adjustOverlayFont(-2)
		}
		return 0
	case 0x200: // WM_MOUSEMOVE
		w.paintOverlay()
		return 0
	case 0x201, 0x202:
		var r rect
		win(user, "GetClientRect", hwnd, uintptr(unsafe.Pointer(&r)))
		hit := w.overlayButton(int32(int16(lp)), int32(int16(lp>>16)), r.right)
		if msg == 0x201 {
			w.overlayPressed = hit
			if hit != 0 {
				win(user, "SetCapture", hwnd)
			}
		} else {
			pressed := w.overlayPressed
			w.overlayPressed = 0
			win(user, "ReleaseCapture")
			if pressed != 0 && pressed == hit {
				switch hit {
				case 1:
					w.adjustOverlayFont(-2)
				case 2:
					w.adjustOverlayFont(2)
				case 3:
					win(user, "PostMessageW", hwnd, 0x10, 0, 0)
				}
			}
		}
		w.paintOverlay()
		return 0
	case 0x215:
		w.overlayPressed = 0
		return 0
	case 0x0010: // WM_CLOSE
		w.stopDesktop()
		win(user, "DestroyWindow", hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		w.overlay = 0
		return 0
	case 0x0021: // WM_MOUSEACTIVATE
		return 3
	case 0x0084: // WM_NCHITTEST
		var r rect
		win(user, "GetWindowRect", hwnd, uintptr(unsafe.Pointer(&r)))
		x, y := int32(int16(lp))-r.left, int32(int16(lp>>16))-r.top
		return overlayHit(x, y, r.right-r.left, r.bottom-r.top, w.scale(8), w.scale(44), w.scale(136))
	case 0x0024: // WM_GETMINMAXINFO
		info := minMaxInfo(lp)
		info[3] = point{w.scale(300), w.scale(100)}
		return 0
	}
	return win(user, "DefWindowProcW", hwnd, uintptr(msg), wp, lp)
}

func (w *window) overlayButton(x, y, width int32) int {
	if y < w.scale(6) || y >= w.scale(42) {
		return 0
	}
	for i := 0; i < 3; i++ {
		left := width - w.scale(int32(136-i*44))
		if x >= left && x < left+w.scale(40) {
			return i + 1
		}
	}
	return 0
}
