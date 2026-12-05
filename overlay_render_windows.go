package main

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

func minMaxInfo(address uintptr) *[5]point { return (*[5]point)(unsafe.Pointer(address)) }

func overlayHit(x, y, width, height, edge, toolbar, buttons int32) uintptr {
	left, right, top, bottom := x < edge, x >= width-edge, y < edge, y >= height-edge
	if top && left {
		return 13
	}
	if top && right {
		return 14
	}
	if bottom && left {
		return 16
	}
	if bottom && right {
		return 17
	}
	if left {
		return 10
	}
	if right {
		return 11
	}
	if top {
		return 12
	}
	if bottom {
		return 15
	}
	if y < toolbar && x >= width-buttons {
		return 1
	}
	return 2
}

func (w *window) adjustOverlayFont(change int32) {
	w.settings.FontSize = max(16, min(56, w.settings.FontSize+change))
	_ = savePreferences(w.root, w.settings)
	w.overlayRenderKey = ""
	w.paintOverlay()
}

func (w *window) paintOverlay() {
	if w.overlay == 0 {
		return
	}
	var r rect
	var cursor point
	win(user, "GetWindowRect", w.overlay, uintptr(unsafe.Pointer(&r)))
	win(user, "GetCursorPos", uintptr(unsafe.Pointer(&cursor)))
	width, height := r.right-r.left, r.bottom-r.top
	if width < 1 || height < 1 {
		return
	}
	hover := cursor.x >= r.left && cursor.x < r.right && cursor.y >= r.top && cursor.y < r.bottom
	line := ""
	waiting := len(w.desktopEntries) == 0 && w.desktopDraft == ""
	if waiting {
		line = "正在等待视频声音…"
		if w.preparing {
			line = "正在装载模型…\n" + engineDescription()
		}
		if w.modelError != "" {
			line = w.modelError
		}
		if w.desktopStopping {
			line = "正在结束字幕…"
		}
	}
	if waiting && w.settings.Language == "en" && w.modelError == "" {
		line = "Waiting for system audio…"
		if w.preparing {
			line = "Loading model…"
		}
		if w.desktopStopping {
			line = "Stopping captions…"
		}
	}
	hot := 0
	if hover {
		hot = w.overlayButton(cursor.x-r.left, cursor.y-r.top, width)
	}
	for i, level := range w.overlayLevels {
		target := 0
		if hot == i+1 {
			target = 28
			if w.overlayPressed == hot {
				target = 60
			}
		}
		w.overlayLevels[i] = level + max(-12, min(12, target-level))
	}
	key := fmt.Sprint(w.overlayLevels, w.overlayPressed) + fmt.Sprintf("%d/%d/%t/%d/%s", width, height, hover, w.settings.FontSize, line) + fmt.Sprint(len(w.desktopEntries), "/", w.desktopDraft)
	if time.Since(w.roll.changed) < 100*time.Millisecond {
		key += fmt.Sprint(time.Now().UnixMilli() / 20)
	}
	if key == w.overlayRenderKey {
		return
	}
	w.overlayRenderKey = key
	w.overlayHover = hover
	// A 1/255 alpha surface remains visually transparent but receives hover and resize input.
	// A color-key window cannot receive mouse input in its transparent background.
	type bitmapInfo struct {
		Size                   uint32
		Width, Height          int32
		Planes, BitCount       uint16
		Compression, ImageSize uint32
		XPels, YPels           int32
		Used, Important        uint32
	}
	info := bitmapInfo{Size: 40, Width: width, Height: -height, Planes: 1, BitCount: 32}
	dc := win(gdi, "CreateCompatibleDC", 0)
	if dc == 0 {
		return
	}
	defer win(gdi, "DeleteDC", dc)
	var memory uintptr
	bitmap := win(gdi, "CreateDIBSection", dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&memory)), 0, 0)
	if bitmap == 0 {
		return
	}
	defer win(gdi, "DeleteObject", bitmap)
	previous := win(gdi, "SelectObject", dc, bitmap)
	defer win(gdi, "SelectObject", dc, previous)
	pixels := unsafe.Slice((*uint32)(unsafe.Pointer(memory)), int(width*height))
	clear(pixels)
	if hover {
		hint := "课听 · 拖动移动，边缘缩放"
		if w.settings.Language == "en" {
			hint = "Drag to move · Resize at edges"
		}
		w.write(dc, hint, rect{w.scale(18), w.scale(10), width - w.scale(140), w.scale(40)}, 12, false, color(0xffffff), 0x24)
		for i, label := range []string{"−", "+", "×"} {
			x := width - w.scale(int32(136-i*44))
			w.write(dc, label, rect{x, w.scale(6), x + w.scale(40), w.scale(42)}, 23, false, color(0xffffff), 0x25)
		}
	}
	bounds := rect{w.scale(18), w.scale(46), width - w.scale(18), height - w.scale(12)}
	size := w.settings.FontSize
	if waiting {
		size = max(16, size-8)
	}
	// Render white glyphs into a grayscale coverage mask. GDI's RGB output
	// cannot be copied directly onto a premultiplied transparent surface.
	if waiting {
		w.write(dc, line, bounds, size, true, color(0xffffff), 0x11)
	} else {
		w.drawRollingText(dc, bounds, size)
		if time.Since(w.roll.changed) < 100*time.Millisecond {
			w.overlayRenderKey = ""
		}
	}
	win(gdi, "GdiFlush")
	outline := make([]byte, len(pixels))
	stroke := max(int32(1), w.scale(2))
	for y := max(int32(0), bounds.top); y < height; y++ {
		for x := int32(0); x < width; x++ {
			ink := byte(pixels[y*width+x])
			if ink == 0 {
				continue
			}
			for dy := -stroke; dy <= stroke; dy++ {
				for dx := -stroke; dx <= stroke; dx++ {
					xx, yy := x+dx, y+dy
					if xx >= 0 && xx < width && yy >= 0 && yy < height && dx*dx+dy*dy <= stroke*stroke {
						idx := yy*width + xx
						outline[idx] = max(outline[idx], ink)
					}
				}
			}
		}
	}
	radius := float64(w.scale(22))
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			i := y*width + x
			ink := pixels[i] & 255
			pixel := uint32(0x01000000)
			if hover {
				dx := max(radius-float64(min(x, width-1-x))-.5, 0)
				dy := max(radius-float64(min(y, height-1-y))-.5, 0)
				inset := min(float64(min(min(x, width-1-x), min(y, height-1-y)))+.5, radius-math.Sqrt(dx*dx+dy*dy))
				pixel = overColor(pixel, 0x201c2b, coverage(inset)*186/255)
				border := coverage(inset) - coverage(inset-float64(w.scale(1)))
				pixel = overColor(pixel, 0xd0c5df, border*185/255)
				if button := w.overlayButton(x, y, width); button != 0 && w.overlayLevels[button-1] > 0 {
					cx := width - w.scale(int32(136-(button-1)*44)) + w.scale(20)
					dist := math.Hypot(float64(x-cx), float64(y-w.scale(24)))
					pixel = overColor(pixel, 0xffffff, coverage(float64(w.scale(18))-dist)*uint32(w.overlayLevels[button-1])/255)
				}
			}
			if outline[i] != 0 {
				pixel = overColor(pixel, 0x16121c, uint32(outline[i]))
			}
			pixels[i] = overColor(pixel, 0xffffff, ink)
		}
	}
	position := point{r.left, r.top}
	sizePoint := point{width, height}
	origin := point{}
	blend := [4]byte{0, 0, 255, 1}
	w.overlayLastPaintOK = win(user, "UpdateLayeredWindow", w.overlay, 0, uintptr(unsafe.Pointer(&position)), uintptr(unsafe.Pointer(&sizePoint)), dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend[0])), 2) != 0
}

func coverage(inset float64) uint32 { return uint32(min(1, max(0, inset+.5))*255 + .5) }

// Source-over composite onto a premultiplied BGRA DIB.
func overColor(dst, rgb, a uint32) uint32 {
	if a == 0 {
		return dst
	}
	inv := 255 - a
	out := (a + ((dst>>24)*inv+127)/255) << 24
	for shift := uint(0); shift < 24; shift += 8 {
		out |= ((((rgb>>shift)&255)*a + ((dst>>shift)&255)*inv + 127) / 255) << shift
	}
	return out
}

type captionRoll struct {
	width, size           int32
	consumed              int
	committed, shown, old [2]string
	changed               time.Time
}

// Keep only the visible tail; the transcript retains every finalized phrase.
func wrapTail(rows [2]string, text string, fit func(string) int) [2]string {
	text = rows[1] + strings.Join(strings.Fields(text), " ")
	for len(text) > 0 {
		n := fit(text)
		if n <= 0 || n >= len(text) {
			rows[1] = text
			break
		}
		rows[0] = text[:n]
		text = text[n:]
	}
	return rows
}

func (w *window) drawRollingText(dc uintptr, b rect, size int32) {
	r := &w.roll
	height := b.bottom - b.top
	for size > 10 && w.scale(size+6)*2 > height {
		size--
	}
	width := b.right - b.left
	if width != r.width || size != r.size || r.consumed > len(w.desktopEntries) {
		*r = captionRoll{width: width, size: size}
	}
	font := win(gdi, "SelectObject", dc, w.font(size, true))
	defer win(gdi, "SelectObject", dc, font)
	fit := func(s string) int {
		chars := utf16.Encode([]rune(s))
		var count int32
		var extent point
		win(gdi, "GetTextExtentExPointW", dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)), uintptr(width), uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&extent)))
		if int(count) >= len(chars) {
			return len(s)
		}
		index, units := 0, 0
		for pos, c := range s {
			if units >= int(count) && pos > 0 {
				return pos
			}
			index = pos
			units += utf16.RuneLen(c)
		}
		if index == 0 {
			return len(s)
		}
		return index
	}
	for ; r.consumed < len(w.desktopEntries); r.consumed++ {
		r.committed = wrapTail(r.committed, w.desktopEntries[r.consumed].Text, fit)
	}
	rows := wrapTail(r.committed, w.desktopDraft, fit)
	// A single line occupies the first row until it wraps.
	if rows[0] == "" {
		rows[0], rows[1] = rows[1], ""
	}
	if rows != r.shown {
		r.old, r.shown = r.shown, rows
		r.changed = time.Now()
	}
	elapsed := time.Since(r.changed)
	roll := r.old[1] != "" && rows[0] != r.old[0] && strings.HasPrefix(rows[0], r.old[1])
	for i, row := range rows {
		box := b
		box.top += int32(i) * w.scale(size+6)
		old := r.old[i]
		if roll && elapsed < 40*time.Millisecond {
			alpha := uint32(255)
			if i == 0 {
				alpha = uint32(220 - 180*elapsed/(40*time.Millisecond))
			}
			w.write(dc, old, box, size, true, color(alpha*0x010101), 0x20)
			continue
		}
		if roll {
			if i == 0 {
				old = r.old[1]
			} else {
				old = ""
			}
		}
		alpha := uint32(255)
		if elapsed < 100*time.Millisecond {
			alpha = uint32(145 + 110*elapsed/(100*time.Millisecond))
		}
		w.write(dc, row, box, size, true, color(alpha*0x010101), 0x20)
		if alpha < 255 {
			a, b := []rune(old), []rune(row)
			n := 0
			for n < len(a) && n < len(b) && a[n] == b[n] {
				n++
			}
			if n > 0 {
				w.write(dc, string(b[:n]), box, size, true, color(0xffffff), 0x20)
			}
		}
	}
}
