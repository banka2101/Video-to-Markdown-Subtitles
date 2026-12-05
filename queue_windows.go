package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func chooseFolder(owner uintptr) (string, error) {
	cls := webGUID(0xdc1c5a9c, 0xe88a, 0x4dde, [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7})
	iid := webGUID(0xd57c7288, 0xd4ad, 0x4768, [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60})
	var d *comObject
	hr := win(webOle, "CoCreateInstance", uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&d)))
	if int32(hr) < 0 || d == nil {
		return "", fmt.Errorf("无法选择文件夹")
	}
	defer d.call(2)
	var flags uint32
	d.call(10, uintptr(unsafe.Pointer(&flags)))
	d.call(9, uintptr(flags|0x20|0x40|0x02000000))
	d.call(17, uintptr(unsafe.Pointer(wide("选择文件夹，将其中所有视频批量转为独立 MD"))))
	hr = d.call(3, owner)
	if uint32(hr) == 0x800704c7 {
		return "", nil
	}
	if int32(hr) < 0 {
		return "", fmt.Errorf("选择文件夹失败")
	}
	var item *comObject
	if int32(d.call(20, uintptr(unsafe.Pointer(&item)))) < 0 || item == nil {
		return "", fmt.Errorf("无法读取文件夹")
	}
	defer item.call(2)
	var raw *uint16
	item.call(5, 0x80058000, uintptr(unsafe.Pointer(&raw)))
	if raw == nil {
		return "", nil
	}
	defer win(webOle, "CoTaskMemFree", uintptr(unsafe.Pointer(raw)))
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(raw), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(raw, n)), nil
}

func folderVideos(dir string) ([]string, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, item := range items {
		if item.IsDir() {
			continue
		}
		path := filepath.Join(dir, item.Name())
		switch strings.ToLower(filepath.Ext(path)) {
		case ".mp4", ".mkv", ".mov", ".avi", ".webm", ".wmv", ".m4v", ".ts", ".m2ts":
			if valid, err := localMedia(path); err == nil {
				files = append(files, valid)
			}
		}
	}
	logical := syscall.NewLazyDLL("shlwapi.dll").NewProc("StrCmpLogicalW")
	sort.Slice(files, func(i, j int) bool {
		r, _, _ := logical.Call(uintptr(unsafe.Pointer(wide(filepath.Base(files[i])))), uintptr(unsafe.Pointer(wide(filepath.Base(files[j])))))
		return int32(r) < 0
	})
	if len(files) == 0 {
		return nil, fmt.Errorf("文件夹中没有支持的视频")
	}
	return files, nil
}

func (w *window) startQueue(dir string) error {
	w.queueFast = false
	files, err := folderVideos(dir)
	if err != nil {
		return err
	}
	w.queue = files
	w.queueIndex = 0
	w.open(files[0])
	w.batch = true
	w.status = fmt.Sprintf("文件夹任务 1/%d · 正在转写", len(files))
	return nil
}

func (w *window) finishQueueItem() {
	if len(w.queue) == 0 {
		return
	}
	if _, err := exportCaptions(w.root, w.media, w.captions(), true); err != nil {
		w.queueFast = false
		w.status = "自动导出失败：" + err.Error()
		w.queue = nil
		return
	}
	w.queueExported = true
	w.status = fmt.Sprintf("文件夹任务 %d/%d · MD 已保存，等待播放结束", w.queueIndex+1, len(w.queue))
	if w.queueFast {
		w.status = fmt.Sprintf("批量转写 %d/%d · MD 已保存，准备下一个视频", w.queueIndex+1, len(w.queue))
	}
}

func (w *window) advanceQueue() {
	if len(w.queue) == 0 || !w.queueExported || w.player == nil {
		return
	}
	eof := w.player.property("eof-reached")
	if !w.queueFast && eof != "yes" && eof != "true" {
		return
	}
	w.queueIndex++
	if w.queueIndex >= len(w.queue) {
		w.status = fmt.Sprintf("文件夹任务完成，已导出 %d 份 MD", len(w.queue))
		w.queue = nil
		w.queueExported = false
		w.queueFast = false
		if w.checkWeb {
			w.webTestPassed = true
			fmt.Println(w.status)
			win(user, "PostMessageW", w.hwnd, 0x10, 0, 0)
		}
		return
	}
	w.open(w.queue[w.queueIndex])
	if w.queueFast {
		w.waiting = false
		_ = w.player.cmd("set", "pause", "yes")
	}
	w.batch = true
	w.status = fmt.Sprintf("文件夹任务 %d/%d · 正在转写", w.queueIndex+1, len(w.queue))
}

func (w *window) playbackFailure() {
	for _, event := range w.player.events() {
		if event.id == 6 {
			w.loadStarted = true
		}
		if event.id == 8 {
			w.loadPending = false
			w.openedAt = time.Time{}
			w.failed = false
		}
		if event.id == 7 && event.code < 0 && w.loadStarted {
			w.failed = true
			w.loadPending = false
			w.queue = nil
			w.status = "播放器打开失败：" + event.message
			w.openedAt = time.Time{}
		}
	}
	if w.loadPending && !w.openedAt.IsZero() && time.Since(w.openedAt) > 60*time.Second {
		w.status = "读取视频超时，请重试；此提示不代表文件已损坏或加密"
		w.failed = true
		w.loadPending = false
		w.queue = nil
		w.openedAt = time.Time{}
	}
}
