package main

import (
	"fmt"
	"strconv"
	"syscall"
	"time"
)

var securityDLL = syscall.NewLazyDLL("advapi32.dll")

func (w *window) agentState() map[string]any {
	phase := "idle"
	if w.media != "" {
		phase = "paused"
		if w.player != nil && w.player.property("pause") == "no" {
			phase = "playing"
		}
	}
	if w.busy || w.batch {
		phase = "transcribing"
	}
	if w.desktopActive {
		phase = "recording"
	}
	if w.preparing {
		phase = "loading"
	}
	if w.failed {
		phase = "error"
	}
	segments := len(w.desktopEntries)
	if !w.desktopMode {
		segments = 0
		for _, entry := range w.entries {
			if entry.Text != "" {
				segments++
			}
		}
	}
	return map[string]any{"pid": syscall.Getpid(), "phase": phase, "status": w.status, "model": w.settings.Model, "backend": w.settings.Backend, "engine": engineDescription(), "device": deviceDescription(), "media": w.media, "position": w.pos, "duration": w.length, "segments": segments, "fullscreen": w.fullscreen, "subtitleLayout": w.settings.SubtitleLayout, "recording": w.desktopActive, "overlayVisible": w.overlay != 0 && win(user, "IsWindowVisible", w.overlay) != 0, "fontSize": w.settings.FontSize, "queueIndex": w.queueIndex, "queueLength": len(w.queue)}
}

func (w *window) drainAgent() {
	for {
		select {
		case call := <-w.agentRequests:
			call.reply <- w.applyAgent(call.request)
		default:
			return
		}
	}
}

func (w *window) applyAgent(req agentRequest) agentResponse {
	fail := func(message string) agentResponse { return agentError("invalid_state", fmt.Errorf("%s", message)) }
	args := req.Args
	if w.fastTranscribing() {
		switch req.Command {
		case "play", "seek", "open", "unload", "subtitles", "batch-ui", "fullscreen", "layout":
			return fail("请先停止极速转写")
		}
	}
	switch req.Command {
	case "downloads":
		return agentOK(map[string]any{"offers": downloadOffers, "task": downloadSnapshot()})
	case "download":
		if len(args) != 1 {
			return fail("download 需要模型下载 ID")
		}
		if err := startDownload(w.root, args[0]); err != nil {
			return agentError("download_failed", err)
		}
		return agentOK(downloadSnapshot())
	case "cancel-download":
		cancelDownload()
		return agentOK(downloadSnapshot())
	case "status":
		return agentOK(w.agentState())
	case "transcript":
		limit := 200
		if value := req.Options["limit"]; value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 10000 {
				return fail("limit 必须为 1～10000")
			}
			limit = n
		}
		entries := w.captions()
		rows := make([]map[string]any, 0, min(limit, len(entries)))
		for _, entry := range entries[max(0, len(entries)-limit):] {
			rows = append(rows, map[string]any{"start": entry.Start.Seconds(), "end": entry.End.Seconds(), "text": entry.Text})
		}
		return agentOK(map[string]any{"totalSegments": len(entries), "segments": rows})
	case "open":
		if len(args) != 1 {
			return fail("open 需要一个文件路径")
		}
		if w.desktopActive {
			return fail("请先停止系统字幕")
		}
		path, err := localMedia(args[0])
		if err != nil {
			return agentError("invalid_media", err)
		}
		if !w.saveSession() {
			return fail(w.status)
		}
		w.queue = nil
		w.open(path)
		if w.media != path || w.player == nil {
			return fail(w.status)
		}
	case "play", "pause":
		if w.player == nil || w.media == "" || w.desktopMode {
			return fail("没有本地视频")
		}
		w.waiting = false
		value := "yes"
		if req.Command == "play" {
			value = "no"
		}
		if err := w.player.cmd("set", "pause", value); err != nil {
			return agentError("playback_failed", err)
		}
	case "seek":
		if len(args) != 1 || w.player == nil || w.desktopMode {
			return fail("seek 需要本地视频和秒数")
		}
		seconds, err := strconv.ParseFloat(args[0], 64)
		if err != nil || seconds < 0 || seconds > w.length || seconds != seconds {
			return fail("无效的播放秒数")
		}
		if err := w.player.cmd("seek", fmt.Sprint(seconds), "absolute+exact"); err != nil {
			return agentError("playback_failed", err)
		}
	case "unload":
		if w.desktopActive {
			return fail("请先停止系统字幕")
		}
		w.unloadMedia()
		if w.media != "" {
			return fail(w.status)
		}
	case "export":
		if len(args) != 1 || (args[0] != "md" && args[0] != "srt" && args[0] != "both") {
			return fail("export 需要 md、srt 或 both")
		}
		paths := map[string]string{}
		for _, kind := range []string{"md", "srt"} {
			if args[0] != "both" && args[0] != kind {
				continue
			}
			path, err := exportCaptions(w.root, w.media, w.captions(), kind == "md")
			if err != nil {
				return agentError("export_failed", err)
			}
			paths[kind] = path
		}
		return agentOK(paths)
	case "model":
		if len(args) != 1 {
			return fail("model 需要模型 ID")
		}
		if w.busy || w.preparing || w.desktopActive || w.batch || len(w.queue) > 0 || w.player != nil && w.player.property("pause") == "no" {
			return agentError("busy", fmt.Errorf("请先暂停播放并停止转写"))
		}
		backend := req.Options["backend"]
		if backend == "" {
			backend = w.settings.Backend
		}
		if backend != "auto" && backend != "gpu" && backend != "cpu" {
			return fail("backend 只能为 auto、gpu、cpu")
		}
		w.chooseModel(args[0], backend)
		if w.settings.Model != args[0] || w.settings.Backend != backend {
			return fail(w.status)
		}
	case "subtitles":
		if len(args) != 1 || (args[0] != "start" && args[0] != "stop") {
			return fail("subtitles 需要 start 或 stop")
		}
		if args[0] == "start" {
			if len(w.queue) > 0 {
				return fail("请先停止文件夹播放任务")
			}
			if !w.desktopActive {
				w.startDesktop()
			}
		} else {
			w.stopDesktop()
		}
	case "overlay":
		if len(args) < 1 {
			return fail("overlay 需要 show、hide、font 或 bounds")
		}
		switch args[0] {
		case "show", "hide":
			if w.overlay == 0 {
				return fail("没有运行中的系统字幕窗口")
			}
			show := uintptr(0)
			if args[0] == "show" {
				show = 4
			}
			win(user, "ShowWindow", w.overlay, show)
		case "font":
			if len(args) != 2 {
				return fail("font 需要 16～56 的字号")
			}
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 16 || n > 56 {
				return fail("字号必须为 16～56")
			}
			w.settings.FontSize = int32(n)
			_ = savePreferences(w.root, w.settings)
			w.overlayRenderKey = ""
			w.paintOverlay()
		case "bounds":
			if len(args) != 5 || w.overlay == 0 {
				return fail("bounds 需要 X Y WIDTH HEIGHT 和运行中的字幕窗口")
			}
			var bounds [4]int32
			for i := range bounds {
				n, err := strconv.ParseInt(args[i+1], 10, 32)
				if err != nil {
					return fail("bounds 必须为整数")
				}
				bounds[i] = int32(n)
			}
			if bounds[2] < 300 || bounds[3] < 100 || bounds[2] > 16000 || bounds[3] > 16000 {
				return fail("字幕窗口尺寸超出范围")
			}
			win(user, "SetWindowPos", w.overlay, 0, uintptr(bounds[0]), uintptr(bounds[1]), uintptr(bounds[2]), uintptr(bounds[3]), 0x14)
			w.settings.OverlayBounds = bounds
			_ = savePreferences(w.root, w.settings)
			w.overlayRenderKey = ""
			w.paintOverlay()
		default:
			return fail("未知 overlay 子命令")
		}
	case "layout":
		if len(args) != 1 || (args[0] != "overlay" && args[0] != "separate") {
			return fail("layout 需要 overlay 或 separate")
		}
		w.changeSubtitleLayout(args[0])
	case "fullscreen":
		if len(args) != 1 || (args[0] != "enter" && args[0] != "exit") {
			return fail("fullscreen 需要 enter 或 exit")
		}
		if w.media == "" || w.desktopMode {
			return fail("没有本地视频")
		}
		want := args[0] == "enter"
		if want != w.fullscreen {
			w.toggleFullscreen()
		}
	case "batch-ui":
		if len(args) != 1 {
			return fail("batch-ui 需要文件夹路径")
		}
		if w.desktopActive {
			return fail("请先停止系统字幕")
		}
		if !w.saveSession() {
			return fail(w.status)
		}
		if err := w.startQueue(args[0]); err != nil {
			return agentError("invalid_media", err)
		}
	case "close":
		if !w.saveSession() {
			return fail(w.status)
		}
		time.AfterFunc(100*time.Millisecond, func() { win(user, "PostMessageW", w.hwnd, 0x10, 0, 0) })
	default:
		return agentError("unknown_command", fmt.Errorf("未知命令 %q；使用 --cli help 查看", req.Command))
	}
	if w.web != nil {
		w.web.send()
	}
	return agentOK(w.agentState())
}
