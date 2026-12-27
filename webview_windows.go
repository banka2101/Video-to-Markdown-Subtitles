// WebView2 COM interop is adapted from banka2101/paddleocr-portable (MIT).
package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed web/index.html
var pageHTML string

//go:embed web/app.css
var pageCSS string

//go:embed web/locale.js
var localeJS string

//go:embed web/app.js
var pageJS string

//go:embed web/interaction-check.js
var interactionCheckJS string

//go:embed web/material.bundle.js
var componentsJS string

//go:embed web/icons.woff2
var iconFont []byte

//go:embed web/Inter-latin.woff2
var interFont []byte

//go:embed web/WebView2Loader.dll
var loaderBytes []byte

type webShell struct {
	owner            *window
	loader           *syscall.DLL
	controller, view uintptr
	callbacks        []*webHandler
	ready            bool
	lastState        []byte
	pending          []webRequest
}

var traceUI string

func (s *webShell) trace(format string, args ...any) {
	if traceUI != "1" {
		return
	}
	f, err := os.OpenFile(filepath.Join(s.owner.root, ".runtime", "interaction.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err == nil {
		defer f.Close()
		fmt.Fprintf(f, format+"\n", args...)
	}
}

type webHandler struct {
	vtable *[4]uintptr
	iid    syscall.GUID
	invoke func(uintptr, uintptr)
}

var webUnknown = syscall.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}

var webHandlers = [4]uintptr{
	syscall.NewCallback(func(h *webHandler, iid *syscall.GUID, out *uintptr) uintptr {
		if out == nil {
			return 0x80004003
		}
		*out = 0
		if iid != nil && (*iid == h.iid || *iid == webUnknown) {
			*out = uintptr(unsafe.Pointer(h))
			return 0
		}
		return 0x80004002
	}),
	syscall.NewCallback(func(uintptr) uintptr { return 1 }),
	syscall.NewCallback(func(uintptr) uintptr { return 1 }),
	syscall.NewCallback(func(h *webHandler, a, b uintptr) uintptr { h.invoke(a, b); return 0 }),
}

func webGUID(a uint32, b, c uint16, d [8]byte) syscall.GUID {
	return syscall.GUID{Data1: a, Data2: b, Data3: c, Data4: d}
}

var (
	webEnvID        = webGUID(0x4e8a3389, 0xc9d8, 0x4bd2, [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d})
	webControllerID = webGUID(0x6c4819f3, 0xc9b7, 0x4260, [8]byte{0x81, 0x27, 0xc9, 0xf5, 0xbd, 0xe7, 0xf6, 0x8c})
	webNavID        = webGUID(0x9adbe429, 0xf36d, 0x432b, [8]byte{0x9d, 0xdc, 0xf8, 0x88, 0x1f, 0xbd, 0x76, 0xe3})
	webMessageID    = webGUID(0x57213f19, 0x00e6, 0x49fa, [8]byte{0x8e, 0x07, 0x89, 0x8e, 0xa0, 0x1e, 0xcb, 0xd2})
	webWindowID     = webGUID(0xd4c185fe, 0xc81c, 0x4989, [8]byte{0x97, 0xaf, 0x2d, 0x3f, 0xa7, 0xab, 0x56, 0x51})
	webObjectsID    = webGUID(0x06fc7ab7, 0xc90c, 0x4297, [8]byte{0x93, 0x89, 0x33, 0xca, 0x01, 0xcf, 0x6d, 0x5e})
	webFileID       = webGUID(0xf2c19559, 0x6bc1, 0x4583, [8]byte{0xa7, 0x57, 0x90, 0x02, 0x1b, 0xe9, 0xaf, 0xec})
	webOle          = syscall.NewLazyDLL("ole32.dll")
)

func (s *webShell) handler(iid syscall.GUID, f func(uintptr, uintptr)) *webHandler {
	h := &webHandler{vtable: &webHandlers, iid: iid, invoke: f}
	s.callbacks = append(s.callbacks, h)
	return h
}

func (w *window) startWeb() {
	profile := filepath.Join(w.root, ".runtime", "webview")
	if err := os.MkdirAll(profile, 0755); err != nil {
		return
	}
	runtimeDir := filepath.Dir(profile)
	cfg := map[string]string{
		"WEBVIEW2_USER_DATA_FOLDER": profile, "TEMP": runtimeDir, "TMP": runtimeDir,
		"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS": "--disable-logging --disable-crash-reporter --disable-background-networking --disable-component-update --disable-gpu-shader-disk-cache --disk-cache-size=1048576 --media-cache-size=1048576",
	}
	for key, value := range cfg {
		if os.Setenv(key, value) != nil {
			return
		}
	}
	path := filepath.Join(runtimeDir, "WebView2Loader.dll")
	if current, _ := os.ReadFile(path); !bytes.Equal(current, loaderBytes) {
		if err := os.WriteFile(path, loaderBytes, 0644); err != nil {
			return
		}
	}
	lib, err := loadDLL(path)
	if err != nil {
		return
	}
	create, err := lib.FindProc("CreateCoreWebView2EnvironmentWithOptions")
	if err != nil {
		_ = lib.Release()
		return
	}
	s := &webShell{owner: w, loader: lib}
	w.web = s
	h := s.handler(webEnvID, s.environment)
	profile16 := wide(profile)
	hr, _, _ := create.Call(0, uintptr(unsafe.Pointer(profile16)), 0, uintptr(unsafe.Pointer(h)))
	if int32(hr) < 0 {
		s.report("CreateEnvironment", hr)
		s.close()
		w.web = nil
	}
}

func (s *webShell) environment(hr, value uintptr) {
	s.report("EnvironmentCompleted", hr)
	if int32(hr) < 0 || value == 0 {
		return
	}
	env := (*comObject)(unsafe.Pointer(value))
	s.report("CreateController", env.call(3, s.owner.hwnd, uintptr(unsafe.Pointer(s.handler(webControllerID, s.start)))))
}

func (s *webShell) start(hr, value uintptr) {
	s.report("ControllerCompleted", hr)
	if int32(hr) < 0 || value == 0 {
		return
	}
	controller := (*comObject)(unsafe.Pointer(value))
	controller.call(1)
	s.controller = value
	hr = controller.call(25, uintptr(unsafe.Pointer(&s.view)))
	s.report("get_CoreWebView2", hr)
	if int32(hr) < 0 || s.view == 0 {
		return
	}
	view := (*comObject)(unsafe.Pointer(s.view))
	var settings *comObject
	view.call(3, uintptr(unsafe.Pointer(&settings)))
	if settings != nil {
		for _, setter := range []int{8, 10, 12, 16, 18} {
			settings.call(setter, 0)
		}
		settings.call(2)
	}
	if !s.listen(7, webNavID, func(_, args uintptr) {
		nav := (*comObject)(unsafe.Pointer(args))
		uri := coText(nav, 3)
		if s.owner.checkWeb {
			fmt.Println("WebView navigates:", uri[:min(len(uri), 42)])
		}
		if uri != "about:blank" && (s.ready || !strings.HasPrefix(uri, "data:text/html")) {
			nav.call(8, 1)
		}
	}) || !s.listen(44, webWindowID, func(_, args uintptr) { (*comObject)(unsafe.Pointer(args)).call(6, 1) }) ||
		!s.listen(34, webMessageID, s.receive) {
		return
	}
	s.resize()
	controller.call(4, 1)
	css := strings.NewReplacer("@@ICONS@@", base64.StdEncoding.EncodeToString(iconFont),
		"@@INTER@@", base64.StdEncoding.EncodeToString(interFont)).Replace(pageCSS)
	html := strings.NewReplacer("@@CSS@@", css, "@@APP@@", localeJS+"\n"+pageJS, "@@MATERIAL@@", componentsJS).Replace(pageHTML)
	info, _ := os.Stat(s.owner.webTestMedia)
	if s.owner.checkWeb && s.owner.webTestMedia != "" && info != nil && !info.IsDir() {
		html = strings.Replace(html, "</body>", "<script>"+interactionCheckJS+"</script></body>", 1)
	}
	s.report("NavigateToString", view.call(6, uintptr(unsafe.Pointer(wide(html)))))
}

func (s *webShell) listen(slot int, iid syscall.GUID, fn func(uintptr, uintptr)) bool {
	var token int64
	view := (*comObject)(unsafe.Pointer(s.view))
	hr := view.call(slot, uintptr(unsafe.Pointer(s.handler(iid, fn))), uintptr(unsafe.Pointer(&token)))
	s.report(fmt.Sprintf("RegisterEvent[%d]", slot), hr)
	return int32(hr) >= 0
}

func (s *webShell) report(stage string, hr uintptr) {
	if s.owner.checkWeb || int32(hr) < 0 {
		fmt.Printf("WebView2 %s: 0x%08X\n", stage, uint32(hr))
	}
}

func coText(object *comObject, slot int) string {
	var raw *uint16
	object.call(slot, uintptr(unsafe.Pointer(&raw)))
	if raw == nil {
		return ""
	}
	defer win(webOle, "CoTaskMemFree", uintptr(unsafe.Pointer(raw)))
	count := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(raw), 2*count)) != 0 {
		count++
	}
	return syscall.UTF16ToString(unsafe.Slice(raw, count))
}

type webRequest struct {
	Profile       string  `json:"profile"`
	Text          string  `json:"text"`
	Enabled       bool    `json:"enabled"`
	Gains         [5]int  `json:"gains"`
	Language      string  `json:"language"`
	Action        string  `json:"action"`
	Button        int     `json:"button"`
	Position      float64 `json:"position"`
	X             int32   `json:"x"`
	Y             int32   `json:"y"`
	Width         int32   `json:"width"`
	Height        int32   `json:"height"`
	Material      bool    `json:"material"`
	Detail        string  `json:"detail"`
	ModelID       string  `json:"modelId"`
	Backend       string  `json:"backend"`
	Layout        string  `json:"layout"`
	ControlHeight int32   `json:"controlHeight"`
	APIKey        string  `json:"apiKey"`
	LiveMode      string  `json:"liveMode"`
	ClearKey      bool    `json:"clearKey"`
	path          string
}

func (s *webShell) receive(_ uintptr, value uintptr) {
	args := (*comObject)(unsafe.Pointer(value))
	source := coText(args, 3)
	if source != "about:blank" && !strings.HasPrefix(source, "data:text/html") {
		return
	}
	var req webRequest
	payload := coText(args, 4) // get_WebMessageAsJson supports object-valued postMessage.
	if len(payload) > 150000 || json.Unmarshal([]byte(payload), &req) != nil {
		return
	}
	if s.owner.checkWeb && req.Action != "videoBounds" {
		fmt.Printf("WebView2 message %s %s\n", req.Action, req.Detail)
	}
	if req.Action == "drop" {
		req.path = webDropPath(args)
	}
	s.pending = append(s.pending, req)
	win(user, "PostMessageW", s.owner.hwnd, 0x8001, 0, 0)
}

// Handle dialogs and native commands outside WebView2's event callback.
func (s *webShell) drain() {
	pending := s.pending
	s.pending = nil
	for _, req := range pending {
		s.apply(req)
	}
}

func (s *webShell) apply(req webRequest) {
	w := s.owner
	defer w.syncFastView(w.fastTranscribing())
	if w.fastTranscribing() {
		switch req.Action {
		case "folder", "fullscreen", "seek", "unload", "drop", "subtitleLayout", "showModels":
			return
		}
	}
	s.trace("action=%s modelDialog=%v model=%s backend=%s", req.Action, w.modelDialog, req.ModelID, req.Backend)
	switch req.Action {
	case "ready":
		if !req.Material {
			return
		}
		s.ready = true
		(*comObject)(unsafe.Pointer(s.controller)).call(4, 1)
		s.send()
		if !w.checkWeb {
			win(user, "ShowWindow", w.hwnd, 5)
		}
		if w.checkWeb {
			fmt.Println("WebView2 ready; Google Material buttons registered")
			if w.webTestMedia == "" {
				win(user, "PostMessageW", w.hwnd, 0x10, 0, 0)
			} else {
				if info, err := os.Stat(w.webTestMedia); err == nil && info.IsDir() {
					if err := w.startQueue(w.webTestMedia); err != nil {
						w.status = err.Error()
					} else {
						w.queueFast = true
						w.waiting = false
						_ = w.player.cmd("set", "pause", "yes")
					}
				} else {
					w.open(w.webTestMedia)
				}
				if w.player != nil {
					_ = w.player.cmd("set", "mute", "yes")
				}
			}
		}
	case "verified":
		if w.checkWeb && w.webTestMedia != "" && strings.HasSuffix(w.status, ".srt") &&
			w.webVideo.right > w.webVideo.left && w.webVideo.bottom > w.webVideo.top {
			w.webTestPassed = true
			fmt.Printf("WebView2 video viewport %dx%d, Qwen3 and MD/SRT passed (%d segments)\n",
				w.webVideo.right-w.webVideo.left, w.webVideo.bottom-w.webVideo.top, len(w.captions()))
			fmt.Printf("Video decoder=%s; subtitle track=%s; visible subtitle=%s\n", w.player.property("hwdec-current"), w.player.property("sid"), w.player.property("sub-text"))
			win(user, "PostMessageW", w.hwnd, 0x10, 0, 0)
		}
	case "testPlaybackKey":
		if w.checkWeb && (req.Button == 32 || req.Button == 37 || req.Button == 39) {
			win(user, "PostMessageW", w.hwnd, 0x100, uintptr(req.Button), 0)
		}
	case "testEndedDesktop":
		if w.checkWeb {
			w.desktopMode = true
			w.desktopActive = true
			w.desktopStop = make(chan struct{})
			w.desktopOut = make(chan desktopResult, 1)
			w.desktopOut <- desktopResult{finished: true}
			w.tickDesktop()
		}
	case "testRightClick":
		if w.checkWeb {
			win(user, "PostMessageW", w.hwnd, 0x205, 0, uintptr(w.width-8)|uintptr(w.height-8)<<16)
		}
	case "playerMenu":
		w.openPlayerMenu(req.X, req.Y)
	case "closePlayerMenu":
		if req.Detail == "dismiss" {
			w.menuDismissUntil = time.Now().Add(350 * time.Millisecond)
		}
		w.closePlayerMenu()
	case "playerOption":
		w.applyPlayerOption(req)
	case "menuBounds":
		if w.playerMenu.Page != "" && req.Width > 0 && req.Height > 0 {
			w.playerMenu.bounds = rect{req.X, req.Y, req.X + req.Width, req.Y + req.Height}
			s.moveVideo()
		}
	case "testVideoClick":
		if w.checkWeb {
			win(user, "PostMessageW", w.hwnd, 0x202, 0, uintptr(w.width/2)|uintptr(w.height/2)<<16)
		}
	case "testReport":
		if w.checkWeb {
			fmt.Println("Interaction:", req.Detail)
		}
	case "testFailure":
		if w.checkWeb {
			w.status = req.Detail
			fmt.Println("Interaction failed:", req.Detail)
			win(user, "PostMessageW", w.hwnd, 0x10, 0, 0)
		}
	case "interactionVerified":
		if w.checkWeb {
			w.webTestPassed = true
			fmt.Println("Material selection, model switching, both fullscreen layouts, auto-hide, unload, MD/SRT passed")
			win(user, "PostMessageW", w.hwnd, 0x10, 0, 0)
		}
	case "scriptError":
		if !s.ready {
			(*comObject)(unsafe.Pointer(s.controller)).call(4, 0)
			w.status = "Web 界面加载失败：" + req.Detail
			win(user, "DestroyWindow", w.hwnd)
		}
	case "button":
		if req.Button >= openID && req.Button <= srtID {
			w.action(req.Button)
		}
	case "folder":
		if w.desktopActive || len(w.queue) > 0 {
			return
		}
		dir, err := chooseFolder(w.hwnd)
		if err == nil && dir != "" {
			err = w.startQueue(dir)
			if err == nil {
				w.queueFast = true
				w.waiting = false
				_ = w.player.cmd("set", "pause", "yes")
			}
		}
		if err != nil {
			w.status = err.Error()
		}
	case "fullscreen":
		w.toggleFullscreen()
	case "unload":
		w.unloadMedia()
	case "fontUp", "fontDown", "captionPosition":
		if req.Action == "captionPosition" {
			w.settings.VideoTop = !w.settings.VideoTop
		} else if req.Action == "fontUp" {
			w.settings.VideoSize = min(48, w.settings.VideoSize+2)
		} else {
			w.settings.VideoSize = max(16, w.settings.VideoSize-2)
		}
		w.lastMotion = time.Now()
		w.subtitleDirty = true
		_ = savePreferences(w.root, w.settings)
	case "subtitleLayout":
		w.changeSubtitleLayout(req.Layout)
	case "showHotwords":
		w.hotwordDialog = true
		win(user, "ShowWindow", w.video, 0)
	case "closeHotwords":
		w.hotwordDialog = false
	case "deleteHotwords":
		w.deleteHotwords(req.Profile)
	case "saveHotwords", "enableHotwords":
		w.editHotwords(req)
	case "openHotwords":
		win(shell, "ShellExecuteW", w.hwnd, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(filepath.Join(w.root, "hotwords")))), 0, 0, 1)
	case "importHotwords":
		w.importHotwords()
	case "showModels":
		w.modelDialog = true
		w.refreshModelCatalog()
		win(user, "ShowWindow", w.video, 0)
	case "downloadModel":
		if err := startDownload(w.root, req.ModelID); err != nil {
			w.status = err.Error()
		}
	case "cancelDownload":
		cancelDownload()
	case "downloadSource":
		if offer, ok := findOffer(req.ModelID); ok {
			page := offer.Page
			if page == "" {
				page = "https://modelscope.cn/models/" + offer.Repo
			}
			win(shell, "ShellExecuteW", w.hwnd, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(page))), 0, 0, 1)
		}
	case "closeModels":
		w.modelDialog = false
	case "modelDialogClosed":
		if !w.fastTranscribing() && !w.modelDialog && !w.hotwordDialog && w.media != "" && !w.desktopMode {
			win(user, "ShowWindow", w.video, 5)
		}
	case "uninstallModel":
		w.uninstallModel(req.ModelID)
	case "rescanModels":
		w.refreshModelCatalog()
		w.status = fmt.Sprintf("已找到 %d 个完整模型", len(w.catalog))
	case "selectModel":
		w.chooseModel(req.ModelID, req.Backend)
	case "saveDeepSeek":
		w.saveDeepSeekSettings(req.APIKey, req.LiveMode, req.ClearKey)
	case "testDeepSeek":
		w.startDeepSeekTest(req.APIKey)
	case "openDeepSeekDocs":
		win(shell, "ShellExecuteW", w.hwnd, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide("https://api-docs.deepseek.com/zh-cn/guides/asr/"))), 0, 0, 1)
	case "stopFast":
		if w.fastTranscribing() {
			w.action(batchID)
		}
	case "setLanguage":
		if req.Language == "en" || req.Language == "zh-CN" {
			settings := w.settings
			settings.Language = req.Language
			if err := savePreferences(w.root, settings); err == nil {
				w.settings = settings
				w.overlayRenderKey = ""
			} else {
				w.status = err.Error()
			}
		}
	case "openExports":
		path := filepath.Join(w.root, "exports")
		if err := os.MkdirAll(path, 0755); err != nil {
			w.status = "创建输出文件夹失败：" + err.Error()
		} else if code := win(shell, "ShellExecuteW", w.hwnd, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(path))), 0, 0, 1); code <= 32 {
			w.status = "打开输出文件夹失败：" + path
		}
	case "openModels":
		w.openModelsFolder()
	case "drop":
		if s.ready && filepath.IsAbs(req.path) && !w.desktopActive {
			w.queue = nil
			w.open(req.path)
		}
	case "seek":
		if w.player != nil && !w.desktopMode && !math.IsNaN(req.Position) && req.Position >= 0 && req.Position <= w.length {
			_ = w.player.cmd("seek", fmt.Sprintf("%.3f", req.Position), "absolute+exact")
		}
	case "videoBounds":
		if req.X < 0 || req.Y < 0 || req.Width < 0 || req.Height < 0 {
			return
		}
		r := rect{min(w.width, req.X), min(w.height, req.Y), min(w.width, req.X+req.Width), min(w.height, req.Y+req.Height)}
		if w.webVideo != r {
			w.subtitleDirty = true
		}
		w.webVideo = r
		w.controlHeight = max(0, min(w.scale(160), req.ControlHeight))
		s.moveVideo()
	}
}

func webDropPath(args *comObject) string {
	var extended, collection, item, file *comObject
	if int32(args.call(0, uintptr(unsafe.Pointer(&webObjectsID)), uintptr(unsafe.Pointer(&extended)))) < 0 || extended == nil {
		return ""
	}
	defer extended.call(2)
	if int32(extended.call(6, uintptr(unsafe.Pointer(&collection)))) < 0 || collection == nil {
		return ""
	}
	defer collection.call(2)
	var count uint32
	if int32(collection.call(3, uintptr(unsafe.Pointer(&count)))) < 0 || count == 0 {
		return ""
	}
	if int32(collection.call(4, 0, uintptr(unsafe.Pointer(&item)))) < 0 || item == nil {
		return ""
	}
	defer item.call(2)
	if int32(item.call(0, uintptr(unsafe.Pointer(&webFileID)), uintptr(unsafe.Pointer(&file)))) < 0 || file == nil {
		return ""
	}
	defer file.call(2)
	return coText(file, 3)
}

func (s *webShell) moveVideo() {
	w := s.owner
	r := w.webVideo
	win(user, "SetWindowPos", w.video, 0, uintptr(r.left), uintptr(r.top),
		uintptr(max(1, r.right-r.left)), uintptr(max(1, r.bottom-r.top)), 0x10)
	width, height := max(1, r.right-r.left), max(1, r.bottom-r.top)
	radius := w.scale(32)
	if w.fullscreen {
		radius = 0
	}
	region := win(gdi, "CreateRoundRectRgn", 0, 0, uintptr(width+1), uintptr(height+1), uintptr(2*radius), uintptr(2*radius))
	if w.fullscreen && w.controlsVisible && (w.settings.SubtitleLayout == "overlay" || w.settings.VideoTop) {
		cut := win(gdi, "CreateRectRgn", 0, uintptr(max(0, w.height-w.controlHeight-r.top)), uintptr(width), uintptr(height))
		win(gdi, "CombineRgn", region, region, cut, 4)
		win(gdi, "DeleteObject", cut)
	}
	if m := w.playerMenu.bounds; w.fullscreen && m.right > m.left {
		radius := uintptr(w.scale(36))
		cut := win(gdi, "CreateRoundRectRgn", uintptr(m.left-r.left), uintptr(m.top-r.top), uintptr(m.right-r.left+1), uintptr(m.bottom-r.top+1), radius, radius)
		win(gdi, "CombineRgn", region, region, cut, 4)
		win(gdi, "DeleteObject", cut)
	}
	if win(user, "SetWindowRgn", w.video, region, 1) == 0 {
		win(gdi, "DeleteObject", region)
	}
}

func (s *webShell) resize() {
	if s.controller == 0 {
		return
	}
	bounds := rect{right: s.owner.width, bottom: s.owner.height}
	(*comObject)(unsafe.Pointer(s.controller)).call(6, uintptr(unsafe.Pointer(&bounds)))
}

func (s *webShell) send() {
	if !s.ready {
		return
	}
	w := s.owner
	var all []caption
	if !w.fastTranscribing() {
		all = w.captions()
	}
	at := time.Duration(w.pos * float64(time.Second))
	var current, display string
	recent := make([]map[string]any, 0, 8)
	first := max(len(all)-8, 0)
	if !w.desktopMode && len(all) > 0 {
		index, _ := slices.BinarySearchFunc(all, at, func(c caption, t time.Duration) int {
			if c.End < t {
				return -1
			}
			if c.Start > t {
				return 1
			}
			return 0
		})
		first = max(index-2, 0)
		if index < len(all) && all[index].Start <= at && at <= all[index].End {
			current = all[index].Text
			for _, cue := range w.videoCues(all[index]) {
				if cue.Start <= at && at < cue.End {
					display = cue.Text
					break
				}
			}
		}
	}
	for _, entry := range all[first:min(first+8, len(all))] {
		recent = append(recent, map[string]any{"time": timestamp(entry.Start, false), "text": entry.Text, "offset": entry.Start.Seconds()})
	}
	title := ""
	if w.media != "" {
		title = filepath.Base(w.media)
	}
	state := map[string]any{
		"playerMenu": w.playerMenu, "gains": w.gains, "title": title, "status": w.status, "adapter": w.adapter, "desktop": w.desktopMode, "recording": w.desktopActive,
		"fast": w.fastTranscribing(), "segmentsDone": len(w.entries), "segmentsTotal": int(math.Ceil(w.length / chunkSeconds)), "fileNumber": w.queueIndex + 1, "fileCount": len(w.queue),
		"batch": w.batch, "hasCaptions": len(all) > 0, "captions": recent, "caption": current, "displayCaption": display, "videoSize": w.settings.VideoSize, "videoTop": w.settings.VideoTop, "pos": w.pos, "length": w.length,
		"queue":          len(w.queue) > 0,
		"fullscreen":     w.fullscreen,
		"engine":         engineDescription(),
		"downloadOffers": downloadOffers, "download": downloadSnapshot(),
		"hotwordDialog": w.hotwordDialog, "hotwordProfiles": hotwordProfiles(w.root, w.settings), "hotwordSupported": selectedHotwordsSupported(w.root),
		"models": modelsWithCloud(w.catalog), "selectedModel": w.settings.Model, "modelDialog": w.modelDialog,
		"deepseekKeySet": resolveDeepSeekKey(w.settings) != "", "deepseekKeyHint": maskAPIKey(resolveDeepSeekKey(w.settings)),
		"deepseekApiKey": resolveDeepSeekKey(w.settings),
		"deepseekLiveMode": w.settings.DeepSeekLiveMode, "deepseekTesting": w.deepseekTesting, "deepseekTestStatus": w.deepseekTestStatus,
		"backend": w.settings.Backend, "deviceStatus": deviceDescription(),
		"modelBusy": w.modelInUse(),
		"preparing": w.preparing, "modelError": w.modelError,
		"language": w.settings.Language, "subtitleLayout": w.settings.SubtitleLayout, "controlsVisible": w.controlsVisible,
		"time": timestamp(at, false), "total": timestamp(time.Duration(w.length*float64(time.Second)), false),
		"speed":   speeds[w.speed],
		"playing": w.player != nil && w.player.property("pause") != "yes" && w.player.property("pause") != "true",
	}
	data, err := json.Marshal(state)
	if err != nil || bytes.Equal(s.lastState, data) {
		return
	}
	s.lastState = data
	s.trace("send dialog=%v busy=%v model=%s", w.modelDialog, w.preparing, w.settings.Model)
	(*comObject)(unsafe.Pointer(s.view)).call(32, uintptr(unsafe.Pointer(wide(string(data)))))
}

func (s *webShell) close() {
	if s.controller != 0 {
		controller := (*comObject)(unsafe.Pointer(s.controller))
		controller.call(24)
		controller.call(2)
	}
	if s.view != 0 {
		(*comObject)(unsafe.Pointer(s.view)).call(2)
	}
	if s.loader != nil {
		_ = s.loader.Release()
	}
}
