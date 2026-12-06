package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

func selectedHotwordsSupported(root string) bool {
	model, err := currentModel(root)
	return err == nil && model.Engine == "gguf" && model.Family == "qwen3-asr"
}

func (w *window) editHotwords(req webRequest) {
	path, err := hotwordPath(w.root, req.Profile)
	if err != nil {
		w.status = err.Error()
		return
	}
	if req.Action == "saveHotwords" {
		if req.Detail == "new" {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				w.status = "同名词表已存在，请修改名称"
				return
			}
		}
		terms, err := parseHotwords(req.Text)
		if err != nil {
			w.status = err.Error()
			return
		}
		old, exists := os.ReadFile(path)
		if err := os.WriteFile(path+".new", []byte(strings.Join(terms, "\n")+"\n"), 0644); err != nil {
			w.status = err.Error()
			return
		}
		if err := os.Rename(path+".new", path); err != nil {
			w.status = err.Error()
			return
		}
		if _, err := hotwordPrompt(w.root, w.settings); err != nil {
			if exists == nil {
				_ = os.WriteFile(path, old, 0644)
			} else {
				_ = os.Remove(path)
			}
			w.status = err.Error()
			return
		}
	} else {
		if _, err := readHotwordFile(w.root, req.Profile); err != nil {
			w.status = err.Error()
			return
		}
		ids := []string{}
		for _, id := range strings.Split(w.settings.Hotwords, "\n") {
			if id != "" && id != req.Profile {
				ids = append(ids, id)
			}
		}
		if req.Enabled {
			ids = append(ids, req.Profile)
		}
		next := w.settings
		next.Hotwords = strings.Join(ids, "\n")
		if _, err := hotwordPrompt(w.root, next); err != nil {
			w.status = err.Error()
			return
		}
		if err := savePreferences(w.root, next); err != nil {
			w.status = err.Error()
			return
		}
		w.settings = next
	}
	w.status = "热词设置已保存，下一段识别生效；已生成的字幕保持原文"
}

func (w *window) importHotwords() {
	var buffer [32768]uint16
	filter := utf16.Encode([]rune("UTF-8 TXT\x00*.txt\x00\x00"))
	dialogInfo := fileDialog{owner: w.hwnd, filter: &filter[0], file: &buffer[0], maxFile: uint32(len(buffer)), flags: 0x1000 | 0x80000}
	dialogInfo.size = uint32(unsafe.Sizeof(dialogInfo))
	result := win(dialog, "GetOpenFileNameW", uintptr(unsafe.Pointer(&dialogInfo)))
	runtime.KeepAlive(filter)
	if result == 0 {
		return
	}
	n := 0
	for n < len(buffer) && buffer[n] != 0 {
		n++
	}
	path := syscall.UTF16ToString(buffer[:n])
	info, err := os.Stat(path)
	if err != nil || info.Size() > 65536 {
		w.status = "词表大小最多 64 KB"
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		w.status = err.Error()
		return
	}
	if len(data) > 65536 {
		w.status = "词表大小最多 64 KB"
		return
	}
	name := filepath.Base(path)
	target, err := hotwordPath(w.root, name)
	if err != nil {
		w.status = err.Error()
		return
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		w.status = fmt.Sprintf("词表 %s 已存在，请修改名称后导入", name)
		return
	}
	w.editHotwords(webRequest{Action: "saveHotwords", Profile: name, Text: string(data)})
}

func (w *window) deleteHotwords(id string) {
	path, err := hotwordPath(w.root, id)
	if err != nil {
		w.status = err.Error()
		return
	}
	// Persist disabling first. A failed removal leaves an editable, disabled file.
	next := w.settings
	var ids []string
	for _, name := range strings.Split(next.Hotwords, "\n") {
		if name != "" && name != id {
			ids = append(ids, name)
		}
	}
	next.Hotwords = strings.Join(ids, "\n")
	if err := savePreferences(w.root, next); err != nil {
		w.status = err.Error()
		return
	}
	w.settings = next
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		w.status = err.Error()
		return
	}
	w.status = "词表已删除"
}
