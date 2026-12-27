package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user   = syscall.NewLazyDLL("user32.dll")
	gdi    = syscall.NewLazyDLL("gdi32.dll")
	shell  = syscall.NewLazyDLL("shell32.dll")
	kernel = syscall.NewLazyDLL("kernel32.dll")
	dialog = syscall.NewLazyDLL("comdlg32.dll")
)

// Keep pointer arguments valid across reentrant Win32 callbacks.
//
//go:uintptrescapes
func win(dll *syscall.LazyDLL, name string, args ...uintptr) uintptr {
	result, _, _ := dll.NewProc(name).Call(args...)
	return result
}

func wide(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

type rect struct{ left, top, right, bottom int32 }
type point struct{ x, y int32 }
type windowClass struct {
	size, style                   uint32
	proc                          uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
	iconSmall                     uintptr
}
type message struct {
	hwnd           uintptr
	msg            uint32
	wParam, lParam uintptr
	time           uint32
	pt             point
	private        uint32
}
type paint struct {
	dc                 uintptr
	erase              int32
	bounds             rect
	restore, incUpdate int32
	reserved           [32]byte
}
type fileDialog struct {
	size                   uint32
	owner, instance        uintptr
	filter, custom         *uint16
	maxCustom, filterIndex uint32
	file                   *uint16
	maxFile                uint32
	fileTitle              *uint16
	maxFileTitle           uint32
	initial, title         *uint16
	flags                  uint32
	fileOffset, extension  uint16
	defaultExt             *uint16
	customData, hook       uintptr
	template               *uint16
	reserved               uintptr
	reservedSize, flagsEx  uint32
}

const (
	openID = 101 + iota
	desktopID
	playID
	backID
	forwardID
	speedID
	batchID
	mdID
	srtID
)

type chunkResult struct {
	generation, offset int
	entry              caption
	eof                bool
	err                error
}

type window struct {
	menuDismissUntil                                            time.Time
	hotwordDialog                                               bool
	playerMenu                                                  playbackMenu
	gains                                                       [5]int
	root                                                        string
	hwnd, video, overlay                                        uintptr
	fonts                                                       map[int]uintptr
	player                                                      *player
	model                                                       chan *recognizer
	result                                                      chan chunkResult
	ctx                                                         context.Context
	cancel                                                      context.CancelFunc
	media, status, adapter                                      string
	entries                                                     map[int]caption
	inFlight                                                    map[int]bool
	inFlightCount                                               int
	generation, search                                          int
	busy, batch, failed                                         bool
	speed                                                       int
	pos, length                                                 float64
	width, height                                               int32
	dpi                                                         int32
	desktopMode, desktopActive, desktopPending, desktopStopping bool
	desktopStop                                                 chan struct{}
	desktopOut                                                  chan desktopResult
	desktopEntries                                              []caption
	desktopDraft                                                string
	roll                                                        captionRoll
	web                                                         *webShell
	webVideo                                                    rect
	checkTimeout                                                *time.Timer
	checkWeb                                                    bool
	webTestMedia                                                string
	webTestPassed                                               bool
	queue                                                       []string
	queueIndex                                                  int
	queueExported                                               bool
	openedAt                                                    time.Time
	loadPending, loadStarted                                    bool
	subtitleDirty                                               bool
	fastMode                                                    bool
	queueFast                                                   bool
	fullscreen                                                  bool
	restoreRect                                                 rect
	restoreStyle                                                uintptr
	waiting                                                     bool
	settings                                                    preferences
	catalog                                                     []modelSpec
	preparing                                                   bool
	prepared                                                    chan preparedModel
	modelError                                                  string
	deepseekTesting                                             bool
	deepseekTestStatus                                          string
	deepseekTestDone                                            chan deepseekTestResult
	overlayPressed                                              int
	overlayLevels                                               [3]int
	lastModelScan                                               time.Time
	overlayHover                                                bool
	overlayRenderKey                                            string
	overlayLastPaintOK                                          bool
	modelDialog                                                 bool
	controlsVisible                                             bool
	controlHeight                                               int32
	lastCursor                                                  point
	lastMotion                                                  time.Time
	agentRequests                                               chan agentCall
	agentInstance                                               agentInstance
	agentHeartbeat                                              time.Time
}

var app *window
var speeds = []string{"1.0", "1.25", "1.5", "2.0"}

func runWindow(root, initial string, checkWeb bool) error {
	runtime.LockOSThread()
	dpiAware := user.NewProc("SetProcessDPIAware")
	dpiAware.Call()
	dpi := int32(win(user, "GetDpiForSystem"))
	if dpi == 0 {
		dpi = 96
	}
	w := &window{root: root, dpi: dpi, fonts: make(map[int]uintptr),
		result: make(chan chunkResult, 16), model: make(chan *recognizer, 1),
		inFlight: make(map[int]bool), deepseekTestDone: make(chan deepseekTestResult, 1),
		status: "选择本地视频", adapter: strings.Join(gpuNames(), " · "), checkWeb: checkWeb}
	if checkWeb {
		w.webTestMedia = initial
	}
	app = w
	w.prepared = make(chan preparedModel, 1)
	w.initModels()
	instance := win(kernel, "GetModuleHandleW", 0)
	win(shell, "SetCurrentProcessExplicitAppUserModelID", uintptr(unsafe.Pointer(wide("Keting.QwenSubtitle"))))
	iconBig, iconSmall := loadAppIcon(48), loadAppIcon(16)
	defer win(user, "DestroyIcon", iconBig)
	defer win(user, "DestroyIcon", iconSmall)
	name := wide("QwenSubtitlePortable")
	wc := windowClass{proc: syscall.NewCallback(windowProc), instance: instance, name: name,
		cursor: win(user, "LoadCursorW", 0, 32512), icon: iconBig, iconSmall: iconSmall}
	wc.size = uint32(unsafe.Sizeof(wc))
	if win(user, "RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		return fmt.Errorf("无法注册窗口类")
	}
	overlayName := wide("QwenSubtitleOverlay")
	wc.name, wc.proc = overlayName, syscall.NewCallback(overlayProc)
	if win(user, "RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		return fmt.Errorf("无法注册字幕窗")
	}
	const useDefault = -0x80000000
	w.hwnd = createControl("QwenSubtitlePortable", "课听 · Video to Markdown", 0x02CF0000, 0,
		useDefault, useDefault, w.scale(1170), w.scale(760), 0, 0)
	if w.hwnd == 0 {
		return fmt.Errorf("无法创建窗口")
	}
	win(user, "SendMessageW", w.hwnd, 0x80, 1, iconBig)
	win(user, "SendMessageW", w.hwnd, 0x80, 0, iconSmall)
	w.video = createControl("STATIC", "", 0x40000000|0x04000000|0x08000000, 0, 0, 0, 1, 1, w.hwnd, 0)
	stopAgent := w.startAgentServer()
	defer stopAgent()
	win(shell, "DragAcceptFiles", w.hwnd, 1)
	win(user, "SetTimer", w.hwnd, 1, 180, 0)
	w.resize()
	if int32(win(webOle, "OleInitialize", 0)) >= 0 {
		defer win(webOle, "OleUninitialize")
		w.startWeb()
	}
	if w.web == nil {
		win(user, "DestroyWindow", w.hwnd)
		return fmt.Errorf("无法启动 WebView2，请检查系统的 WebView2 运行时")
	}
	startupTimeout := time.AfterFunc(20*time.Second, func() { win(user, "PostMessageW", w.hwnd, 0x8002, 0, 0) })
	defer startupTimeout.Stop()
	if checkWeb {
		w.checkTimeout = time.AfterFunc(60*time.Second, func() { win(user, "PostMessageW", w.hwnd, 0x10, 0, 0) })
		defer w.checkTimeout.Stop()
	}
	if initial != "" && !checkWeb {
		w.open(initial)
	}
	w.prepareModel()
	var msg message
	for {
		result := int32(win(user, "GetMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0))
		if result <= 0 {
			break
		}
		if msg.msg == 0x100 && msg.hwnd == w.hwnd && w.fullscreen && w.playerMenu.Page == "" && !w.fastTranscribing() {
			action := map[uintptr]int{32: playID, 37: backID, 39: forwardID}[msg.wParam]
			if action != 0 {
				if msg.wParam != 32 || msg.lParam&(1<<30) == 0 {
					w.action(action)
				}
				continue
			}
		}
		if msg.msg == 0x100 && msg.wParam == 27 && w.fullscreen {
			if w.playerMenu.Page != "" {
				w.closePlayerMenu()
				continue
			}
			w.toggleFullscreen()
			continue
		}
		if msg.msg == 0x100 && msg.wParam == 9 && win(user, "IsDialogMessageW", w.hwnd, uintptr(unsafe.Pointer(&msg))) != 0 {
			continue
		}
		win(user, "TranslateMessage", uintptr(unsafe.Pointer(&msg)))
		win(user, "DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
	}
	if checkWeb && (w.web == nil || !w.web.ready) {
		return fmt.Errorf("WebView2 未加载离线 Material 组件")
	}
	if checkWeb && initial != "" && !w.webTestPassed {
		return fmt.Errorf("WebView2 样片转写或导出验证失败：%s", w.status)
	}
	return nil
}

func createControl(class, title string, style, ex uintptr, x, y, width, height int32, parent, id uintptr) uintptr {
	className, caption := wide(class), wide(title)
	hwnd := win(user, "CreateWindowExW", ex, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(caption)), style, uintptr(x), uintptr(y),
		uintptr(width), uintptr(height), parent, id, win(kernel, "GetModuleHandleW", 0), 0)
	runtime.KeepAlive(className)
	runtime.KeepAlive(caption)
	return hwnd
}

func (w *window) scale(n int32) int32 { return n * w.dpi / 96 }

func windowProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	w := app
	switch msg {
	case 0x201: // A new press can play even just after dismissing the menu.
		w.menuDismissUntil = time.Time{}
	case 0x205: // WM_RBUTTONUP over the native video surface.
		if w.fullscreen {
			w.openPlayerMenu(int32(int16(lp)), int32(int16(lp>>16)))
			return 0
		}
	case 0x202: // The disabled video host routes clicks to its parent.
		if time.Now().Before(w.menuDismissUntil) {
			return 0
		}
		if w.playerMenu.Page != "" {
			w.closePlayerMenu()
			return 0
		}
		x, y := int32(int16(lp)), int32(int16(lp>>16))
		b := w.webVideo
		if w.player != nil && !w.modelDialog && !w.desktopMode && !w.loadPending && x >= b.left && x < b.right && y >= b.top && y < b.bottom {
			w.action(playID)
			w.lastMotion = time.Now()
			return 0
		}
	case 0x0005: // WM_SIZE
		if w.hwnd != 0 {
			w.resize()
		}
	case 0x000F: // WM_PAINT
		var p paint
		win(user, "BeginPaint", hwnd, uintptr(unsafe.Pointer(&p)))
		win(user, "EndPaint", hwnd, uintptr(unsafe.Pointer(&p)))
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0024: // WM_GETMINMAXINFO
		info := (*[5]point)(unsafe.Pointer(lp))
		info[3] = point{w.scale(855), w.scale(565)}
		return 0
	case 0x0113: // WM_TIMER
		w.tick()
		if w.web != nil {
			w.web.send()
		}
		return 0
	case 0x8001:
		if w.web != nil {
			w.web.drain()
		}
		return 0
	case 0x8002:
		if w.web == nil || !w.web.ready {
			w.status = "WebView2 界面初始化超时"
			win(user, "DestroyWindow", hwnd)
		}
		return 0
	case 0x8003:
		w.drainAgent()
		return 0
	case 0x8004:
		if w.desktopMode {
			w.tickDesktop()
			if w.web != nil {
				w.web.send()
			}
		}
		return 0
	case 0x8005:
		w.tick()
		if w.web != nil {
			w.web.send()
		}
		return 0
	case 0x0233: // WM_DROPFILES
		var buf [32768]uint16
		if win(shell, "DragQueryFileW", wp, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) > 0 {
			w.open(syscall.UTF16ToString(buf[:]))
		}
		win(shell, "DragFinish", wp)
		return 0
	case 0x0002: // WM_DESTROY
		shuttingDown.Store(true)
		cancelDownload()
		w.stopDesktop()
		if w.overlay != 0 {
			win(user, "DestroyWindow", w.overlay)
		}
		if w.cancel != nil {
			w.cancel()
		}
		shutdownGPU()
		select {
		case r := <-w.model:
			r.close()
		default:
		}
		if w.player != nil {
			w.player.close()
		}
		if w.web != nil {
			w.web.close()
		}
		for _, f := range w.fonts {
			win(gdi, "DeleteObject", f)
		}
		win(user, "PostQuitMessage", 0)
		return 0
	}
	return win(user, "DefWindowProcW", hwnd, uintptr(msg), wp, lp)
}

func (w *window) choose() {
	var path [32768]uint16
	filter := syscall.StringToUTF16("视频音视频|*.mp4;*.mkv;*.mov;*.avi;*.webm;*.wmv;*.m4v;*.mp3;*.wav;*.m4a;*.flac|所有文件|*.*|")
	for i := range filter {
		if filter[i] == '|' {
			filter[i] = 0
		}
	}
	d := fileDialog{
		owner: w.hwnd, filter: &filter[0], filterIndex: 1, file: &path[0], maxFile: uint32(len(path)),
		title: wide("打开本地视频"), flags: 0x02000000 | 0x80000 | 0x1000 | 0x800 | 0x8,
	}
	d.size = uint32(unsafe.Sizeof(d))
	if win(dialog, "GetOpenFileNameW", uintptr(unsafe.Pointer(&d))) != 0 {
		w.open(syscall.UTF16ToString(path[:]))
	}
	runtime.KeepAlive(filter)
}

func localMedia(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(path, `\\`) {
		return "", fmt.Errorf("请选择本机磁盘上的文件")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mkv", ".mov", ".avi", ".webm", ".wmv", ".m4v", ".mp3", ".wav", ".m4a", ".flac", ".aac", ".ts", ".m2ts":
	default:
		return "", fmt.Errorf("请选择 MP4、MKV 或常见的音视频文件")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("无法打开视频文件")
	}
	return path, nil
}

func (w *window) open(path string) {
	if w.desktopActive {
		return
	}
	path, err := localMedia(path)
	if err != nil {
		w.status = err.Error()
		return
	}
	if w.player == nil {
		w.player, err = openPlayer(w.root, w.video)
		if err != nil {
			w.status = err.Error()
			return
		}
	}
	w.closePlayerMenu()
	w.player.events()
	if err := w.player.cmd("loadfile", path, "replace"); err != nil {
		w.status = err.Error()
		return
	}
	if w.cancel != nil {
		w.cancel()
	}
	w.ctx, w.cancel = context.WithCancel(context.Background())
	w.generation++
	w.pos, w.length, w.search, w.speed = 0, 0, 0, 0
	w.queueExported = false
	w.waiting = true
	w.fastMode = false
	w.subtitleDirty = false
	w.openedAt = time.Now()
	w.loadPending = true
	w.loadStarted = false
	w.batch, w.failed = false, false
	w.desktopMode = false
	w.media, w.status = path, "正在打开视频…"
	w.entries = make(map[int]caption)
	w.inFlight = make(map[int]bool)
	w.player.cmd("set", "pause", "yes")
	w.player.cmd("set", "speed", "1.0")
	w.player.cmd("set", "video-rotate", "0")
	w.player.cmd("set", "panscan", "0")
	visible := "yes"
	if w.settings.SubtitleLayout == "separate" {
		visible = "no"
	}
	w.player.cmd("set", "sub-visibility", visible)
	if !w.queueFast {
		win(user, "ShowWindow", w.video, 5)
	}
	if w.web != nil && w.web.ready {
		w.web.moveVideo()
	}
}

func (w *window) fastTranscribing() bool { return w.fastMode || w.queueFast }

func (w *window) syncFastView(wasFast bool) {
	if wasFast == w.fastTranscribing() {
		return
	}
	if w.fastTranscribing() {
		win(user, "ShowWindow", w.video, 0)
		return
	}
	if !w.modelDialog && !w.hotwordDialog && w.media != "" && !w.desktopMode {
		win(user, "ShowWindow", w.video, 5)
	}
}
func (w *window) action(id int) {
	defer w.syncFastView(w.fastTranscribing())
	if w.fastTranscribing() && id != batchID {
		return
	}
	defer win(user, "InvalidateRect", w.hwnd, 0, 0)
	if id == openID {
		if !w.desktopActive {
			w.queue = nil
			w.choose()
		}
		return
	}
	if id == desktopID {
		if len(w.queue) > 0 {
			return
		}
		if w.desktopActive {
			w.stopDesktop()
		} else {
			w.startDesktop()
		}
		return
	}
	if w.media == "" {
		return
	}
	switch id {
	case playID:
		w.waiting = false
		w.player.cmd("cycle", "pause")
	case backID:
		w.player.cmd("seek", "-10", "relative+exact")
	case forwardID:
		w.player.cmd("seek", "10", "relative+exact")
	case speedID:
		w.speed = (w.speed + 1) % len(speeds)
		w.player.cmd("set", "speed", speeds[w.speed])
	case batchID:
		if w.batch || w.fastTranscribing() {
			w.fastMode = false
			w.batch = false
			w.queue = nil
			w.queueFast = false
			w.status = "极速转写已停止，已完成的内容可导出"
			return
		}
		if len(w.queue) > 0 {
			w.queue = nil
			w.status = "文件夹任务已停止"
		}
		w.fastMode = true
		w.batch = true
		w.waiting = false
		_ = w.player.cmd("set", "pause", "yes")
		w.failed = false
		w.search = 0
	case mdID, srtID:
		path, err := exportCaptions(w.root, w.media, w.captions(), id == mdID)
		if err != nil {
			w.status = err.Error()
		} else {
			w.status = "已保存到 exports / " + filepath.Base(path)
		}
	}
}

func (w *window) isCloudModel() bool {
	return w.settings.Model == deepseekModelID
}

func (w *window) maxParallelChunks() int {
	if !w.isCloudModel() {
		return 1
	}
	if w.batch {
		return 6
	}
	return 3
}

func (w *window) tick() {
	defer w.syncFastView(w.fastTranscribing())
	w.tickAgentFiles()
	w.tickModel()
	w.tickFullscreenControls()
	defer win(user, "InvalidateRect", w.hwnd, 0, 0)
	for {
		select {
		case done := <-w.result:
			if w.inFlightCount > 0 {
				w.inFlightCount--
			}
			w.busy = w.inFlightCount > 0
			if done.generation == w.generation {
				delete(w.inFlight, done.offset)
				if done.err != nil {
					w.failed = true
					w.status = done.err.Error()
				} else {
					w.entries[done.offset] = done.entry
					if w.checkTimeout != nil {
						w.checkTimeout.Reset(60 * time.Second)
					}
					w.subtitleDirty = true
				}
			}
		default:
			goto drainedChunks
		}
	}
drainedChunks:
	if w.desktopMode {
		w.tickDesktop()
		return
	}
	if w.player == nil {
		return
	}
	if !w.fastTranscribing() || w.loadPending || w.length <= 0 {
		w.pos, w.length = w.player.number("time-pos"), w.player.number("duration")
	}
	w.playbackFailure()
	if w.loadPending {
		return
	}
	if w.failed && w.fastTranscribing() {
		w.fastMode = false
		w.queueFast = false
		w.batch = false
		w.queue = nil
	}
	if !w.fastTranscribing() {
		if w.subtitleDirty {
			w.subtitleDirty = false
			if err := w.updatePlaybackSubtitles(); err != nil && !w.failed {
				w.status = "加载字幕失败：" + err.Error()
			}
		}
		w.resumeWhenReady()
	}
	if w.failed && len(w.queue) > 0 {
		w.queue = nil
	}
	w.advanceQueue()
	if w.preparing || w.failed || w.length <= 0 || w.media == "" {
		return
	}
	limit := w.maxParallelChunks()
	if w.inFlightCount >= limit {
		return
	}
	start := max(int(w.pos)/chunkSeconds*chunkSeconds, 0)
	lookahead := []int{start, start + chunkSeconds, start + 2*chunkSeconds}
	if w.isCloudModel() {
		lookahead = append(lookahead, start+3*chunkSeconds)
	}
	for _, offset := range lookahead {
		if w.inFlightCount >= limit {
			return
		}
		_, done := w.entries[offset]
		if !done && !w.inFlight[offset] && float64(offset) < w.length {
			w.schedule(offset)
		}
	}
	if w.batch {
		for w.inFlightCount < limit && float64(w.search) < w.length {
			_, done := w.entries[w.search]
			if !done && !w.inFlight[w.search] {
				w.schedule(w.search)
			}
			w.search += chunkSeconds
		}
		if w.inFlightCount > 0 {
			return
		}
		for offset := 0; float64(offset) < w.length; offset += chunkSeconds {
			if _, ok := w.entries[offset]; !ok {
				w.schedule(offset)
				return
			}
		}
		w.batch = false
		w.status = "完整视频转写完成"
		if w.fastMode {
			w.fastMode = false
			if path, err := exportCaptions(w.root, w.media, w.captions(), true); err != nil {
				w.status = err.Error()
			} else {
				w.status = "极速转写完成 · 已保存 " + filepath.Base(path)
			}
		} else {
			w.finishQueueItem()
		}
	} else if w.inFlightCount == 0 && strings.HasPrefix(w.status, "正在") {
		w.status = engineDescription()
	}
}

func (w *window) schedule(offset int) {
	if w.inFlight == nil {
		w.inFlight = make(map[int]bool)
	}
	w.inFlight[offset] = true
	w.inFlightCount++
	w.busy = true
	if w.batch {
		w.status = fmt.Sprintf("极速转写 · %d / %d 段", len(w.entries), int(w.length)/chunkSeconds+1)
	} else if !strings.HasPrefix(w.status, "已保存") {
		w.status = "正在生成中文字幕…"
	}
	ctx, generation, media := w.ctx, w.generation, w.media
	go func() {
		result := chunkResult{generation: generation, offset: offset}
		var engine *recognizer
		select {
		case engine = <-w.model:
		default:
			engine, result.err = openRecognizer(w.root)
		}
		if result.err == nil {
			if engine.cloud != nil {
				// Cloud runtime is concurrent-safe; return immediately so sibling workers share the HTTP/2 pool.
				select {
				case w.model <- engine:
				default:
				}
				result.entry, result.eof, result.err = chunkCaption(ctx, engine, w.root, media, offset)
			} else {
				result.entry, result.eof, result.err = chunkCaption(ctx, engine, w.root, media, offset)
				w.model <- engine
			}
		}
		w.result <- result
		if w.hwnd != 0 {
			win(user, "PostMessageW", w.hwnd, 0x8005, 0, 0)
		}
	}()
}

func (w *window) captions() []caption {
	if w.desktopMode {
		return w.desktopEntries
	}
	captions := make([]caption, 0, len(w.entries))
	for _, entry := range w.entries {
		if entry.Text != "" {
			captions = append(captions, entry)
		}
	}
	sort.Slice(captions, func(i, j int) bool { return captions[i].Start < captions[j].Start })
	return captions
}
