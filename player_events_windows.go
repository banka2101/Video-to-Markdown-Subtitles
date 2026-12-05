package main

import (
	"fmt"
	"time"
	"unsafe"
)

type mediaEvent struct {
	id      int32
	code    int32
	message string
}

func checkRepeatedMedia(root, path string) error {
	p, err := openPlayer(root, 0)
	if err != nil {
		return err
	}
	defer p.close()
	for i := 0; i < 12; i++ {
		p.events()
		if err = p.cmd("loadfile", path, "replace"); err != nil {
			return err
		}
		loaded := false
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) && !loaded {
			for _, event := range p.events() {
				if event.id == 8 {
					loaded = true
				}
				if event.id == 7 && event.code < 0 {
					return fmt.Errorf("第 %d 次打开失败：%s", i+1, event.message)
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !loaded || p.number("duration") <= 0 {
			return fmt.Errorf("第 %d 次打开超时或无时长", i+1)
		}
		if err = p.cmd("stop"); err != nil {
			return err
		}
	}
	fmt.Println("同一视频连续打开/卸载 12 次，FILE_LOADED 事件与时长均通过")
	return nil
}

func (p *player) events() []mediaEvent {
	if p == nil || p.waitEvent == nil {
		return nil
	}
	var events []mediaEvent
	for i := 0; i < 128; i++ {
		address, _, _ := p.waitEvent.Call(p.handle, 0)
		if address == 0 {
			break
		}
		raw := (*struct {
			ID, Error int32
			Userdata  uint64
			Data      uintptr
		})(unsafe.Pointer(address))
		if raw.ID == 0 {
			break
		}
		event := mediaEvent{id: raw.ID, code: raw.Error}
		if raw.ID == 7 && raw.Data != 0 {
			end := (*struct{ Reason, Error int32 })(unsafe.Pointer(raw.Data))
			event.code = end.Error
			if end.Error < 0 {
				value, _, _ := p.lib.MustFindProc("mpv_error_string").Call(uintptr(end.Error))
				event.message = cstring(value)
			}
		}
		events = append(events, event)
	}
	return events
}
