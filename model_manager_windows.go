package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

type preparedModel struct {
	engine *recognizer
	err    error
}

type deepseekTestResult struct {
	latencyMS int64
	proto     string
	err       error
}

func (w *window) initModels() {
	w.settings = loadPreferences(w.root)
	if err := initHotwords(w.root); err != nil {
		w.status = err.Error()
	}
	selectedBackend.Store(w.settings.Backend)
	w.catalog = scanModels(w.root)
	if w.settings.Model == deepseekModelID {
		selectedModel.Store(deepseekModelSpec())
		if resolveDeepSeekKey(w.settings) == "" {
			w.modelDialog = true
		}
		return
	}
	for _, model := range w.catalog {
		if model.ID == w.settings.Model {
			selectedModel.Store(model)
			return
		}
	}
	if len(w.catalog) > 0 {
		chosen := w.catalog[0]
		selectedModel.Store(chosen)
		w.settings.Model = chosen.ID
		return
	}
	if resolveDeepSeekKey(w.settings) != "" {
		selectedModel.Store(deepseekModelSpec())
		w.settings.Model = deepseekModelID
		return
	}
	w.modelDialog = true
}

func (w *window) prepareModel() {
	if w.preparing {
		return
	}
	w.preparing = true
	w.modelError = ""
	if w.settings.Model == deepseekModelID {
		w.status = "正在连接 DeepSeek 云端 ASR…"
	} else {
		w.status = "正在装载所选模型，完成后会保留在内存中…"
	}
	go func() {
		r, err := openRecognizer(w.root)
		w.prepared <- preparedModel{r, err}
		if w.hwnd != 0 {
			win(user, "PostMessageW", w.hwnd, 0x8005, 0, 0)
		}
	}()
}

func (w *window) tickModel() {
	if w.modelDialog && time.Since(w.lastModelScan) >= time.Second {
		w.refreshModelCatalog()
	}

	select {
	case result := <-w.prepared:
		w.preparing = false
		if result.err != nil {
			w.modelError = result.err.Error()
			w.failed = true
			w.status = w.modelError
		} else {
			w.model <- result.engine
			w.failed = false
			w.status = "模型已就绪 · " + engineDescription()
		}
	default:
	}

	if w.deepseekTestDone != nil {
		select {
		case res := <-w.deepseekTestDone:
			w.deepseekTesting = false
			if res.err != nil {
				w.deepseekTestStatus = "测试失败：" + res.err.Error()
			} else if res.proto != "" {
				w.deepseekTestStatus = fmt.Sprintf("连接正常 · 热连接延迟 %d ms (%s)", res.latencyMS, res.proto)
			} else {
				w.deepseekTestStatus = fmt.Sprintf("连接正常 · 热连接延迟 %d ms", res.latencyMS)
			}
		default:
		}
	}
}

func (w *window) chooseModel(id, backend string) {
	if w.busy || w.preparing || w.desktopActive || w.batch || len(w.queue) > 0 {
		w.status = "请先停止字幕或转写任务，再切换模型"
		return
	}
	if w.player != nil && w.player.property("pause") == "no" {
		w.status = "请先暂停视频，再切换模型"
		return
	}
	if backend != "auto" && backend != "gpu" && backend != "cpu" {
		backend = w.settings.Backend
	}
	if id == w.settings.Model && backend == w.settings.Backend {
		return
	}
	w.catalog = scanModels(w.root)
	for _, model := range modelsWithCloud(w.catalog) {
		if model.ID != id {
			continue
		}
		if !w.saveSession() {
			return
		}
		select {
		case old := <-w.model:
			old.close()
		default:
		}
		shutdownGPU()
		if model.Engine == "deepseek" {
			deviceStatus.Store("云端 API · DeepSeek（免本地 GPU/CPU）")
		} else {
			deviceStatus.Store("正在检测可用推理设备…")
		}
		selectedModel.Store(model)
		selectedBackend.Store(backend)
		w.settings.Model = id
		w.settings.Backend = backend
		_ = savePreferences(w.root, w.settings)
		w.generation++
		w.failed = false
		w.modelError = ""
		w.entries = make(map[int]caption)
		w.inFlight = make(map[int]bool)
		if w.player != nil {
			_ = w.player.cmd("sub-remove")
			w.waiting = false
		}
		w.prepareModel()
		return
	}
	w.status = "模型目录已变化，请重新扫描"
}

func (w *window) saveDeepSeekSettings(apiKey, liveMode string, clearKey bool) {
	if w.modelInUse() {
		w.deepseekTestStatus = "请先暂停播放并结束转写，再修改云端配置"
		return
	}
	next := w.settings
	if clearKey {
		next.DeepSeekAPIKey = ""
	} else if trimmed := strings.TrimSpace(apiKey); trimmed != "" {
		next.DeepSeekAPIKey = trimmed
	}
	if liveMode == "fast" || liveMode == "balanced" || liveMode == "economy" {
		next.DeepSeekLiveMode = liveMode
	}
	if err := savePreferences(w.root, next); err != nil {
		w.deepseekTestStatus = "保存配置失败：" + err.Error()
		return
	}
	w.settings = next
	if clearKey {
		w.deepseekTestStatus = "已清除便携目录中的 DeepSeek API Key"
	} else {
		w.deepseekTestStatus = "DeepSeek 云端配置已保存到便携目录"
	}
	if w.settings.Model == deepseekModelID {
		select {
		case old := <-w.model:
			old.close()
		default:
		}
		w.failed = false
		w.modelError = ""
		w.prepareModel()
	} else if !clearKey && w.settings.Model == "" && resolveDeepSeekKey(w.settings) != "" {
		w.chooseModel(deepseekModelID, w.settings.Backend)
	}
}

func (w *window) startDeepSeekTest(apiKey string) {
	if w.deepseekTesting {
		return
	}
	key := strings.TrimSpace(apiKey)
	if key == "" {
		key = resolveDeepSeekKey(w.settings)
	}
	if key == "" {
		w.deepseekTestStatus = "请先填写 DeepSeek API Key"
		return
	}
	endpoint := resolveDeepSeekEndpoint(w.settings)
	w.deepseekTesting = true
	w.deepseekTestStatus = "正在测试 DeepSeek 云端连接与延迟…"
	if w.deepseekTestDone == nil {
		w.deepseekTestDone = make(chan deepseekTestResult, 1)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ms, proto, err := testDeepSeekConnection(ctx, key, endpoint)
		w.deepseekTestDone <- deepseekTestResult{latencyMS: ms, proto: proto, err: err}
		if w.hwnd != 0 {
			win(user, "PostMessageW", w.hwnd, 0x8005, 0, 0)
		}
	}()
}

func (w *window) saveSession() bool {
	if len(w.captions()) == 0 {
		return true
	}
	path, err := exportCaptions(w.root, w.media, w.captions(), true)
	if err != nil {
		w.status = "保存逐字稿失败：" + err.Error()
		return false
	}
	w.status = "已保存 " + filepath.Base(path)
	return true
}

func (w *window) unloadMedia() {
	if w.desktopActive {
		w.status = "请先停止系统字幕"
		return
	}
	if !w.saveSession() {
		return
	}
	if w.fullscreen {
		w.toggleFullscreen()
	}
	if w.cancel != nil {
		w.cancel()
	}
	w.generation++
	w.queue = nil
	w.queueFast = false
	w.batch = false
	w.fastMode = false
	w.subtitleDirty = false
	w.queueExported = false
	w.waiting = false
	w.media = ""
	w.desktopMode = false
	w.desktopEntries = nil
	w.entries = make(map[int]caption)
	w.inFlight = make(map[int]bool)
	w.pos = 0
	w.openedAt = time.Time{}
	w.loadPending = false
	w.loadStarted = false
	w.length = 0
	w.failed = false
	if w.player != nil {
		_ = w.player.cmd("stop")
	}
	win(user, "ShowWindow", w.video, 0)
	w.status = "视频已卸载，已有逐字稿已保存到 exports"
}

func (w *window) openModelsFolder() {
	path := filepath.Join(w.root, "models")
	win(shell, "ShellExecuteW", w.hwnd, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
}

func (w *window) changeSubtitleLayout(value string) {
	if value != "overlay" && value != "separate" {
		return
	}
	w.settings.SubtitleLayout = value
	w.subtitleDirty = true
	_ = savePreferences(w.root, w.settings)
	if w.player != nil {
		visible := "yes"
		if value == "separate" {
			visible = "no"
		}
		_ = w.player.cmd("set", "sub-visibility", visible)
	}
	if w.web != nil {
		w.web.moveVideo()
	}
	w.status = fmt.Sprintf("字幕布局：%s", map[string]string{"overlay": "画面内透明字幕", "separate": "独立字幕区"}[value])
}

func (w *window) modelInUse() bool {
	return w.preparing || w.busy || w.desktopActive || w.batch || len(w.queue) > 0 || w.player != nil && w.player.property("pause") == "no"
}

func (w *window) refreshModelCatalog() {
	w.lastModelScan = time.Now()
	w.catalog = scanModels(w.root)
	if w.settings.Model == "" || w.settings.Model == deepseekModelID {
		return
	}
	for _, m := range w.catalog {
		if m.ID == w.settings.Model {
			return
		}
	}
	if !w.modelInUse() {
		w.clearMissingModel()
	}
}

func (w *window) clearMissingModel() {
	select {
	case old := <-w.model:
		old.close()
	default:
	}
	shutdownGPU()
	selectedModel.Store(modelSpec{})
	engineState.Store("尚未选择模型")
	deviceStatus.Store("请选择已安装模型")
	w.settings.Model = ""
	_ = savePreferences(w.root, w.settings)
	w.modelError = "请选择或下载识别模型"
	w.failed = true
}

func (w *window) uninstallModel(id string) {
	if id == deepseekModelID {
		w.status = "DeepSeek 云端 ASR 为内置云端引擎，无需卸载"
		return
	}
	dl := downloadSnapshot()
	if w.modelInUse() || dl.Status == "checking" || dl.Status == "downloading" {
		w.status = "请先结束当前任务，再卸载模型"
		return
	}
	for _, spec := range scanModels(w.root) {
		if spec.ID != id {
			continue
		}
		if w.settings.Model == id {
			if !w.saveSession() {
				return
			}
			w.clearMissingModel()
		}
		if err := removeModelFiles(w.root, spec); err != nil {
			w.status = "卸载失败：" + err.Error()
		} else {
			w.status = "已卸载 " + spec.Name
		}
		w.refreshModelCatalog()
		return
	}
	w.refreshModelCatalog()
	w.status = "模型文件已移除"
}

// Only remove files used by this adapter. Preserve user notes and unrelated files.
func removeModelFiles(root string, s modelSpec) error {
	base := filepath.Join(root, "models")
	if filepath.Base(s.ID) != s.ID || strings.HasPrefix(s.ID, ".") || filepath.Join(base, s.ID) != s.Folder {
		return fmt.Errorf("模型目录无效")
	}
	var names []string
	switch s.Engine {
	case "gguf":
		names = []string{filepath.Base(s.Model), filepath.Base(s.Projector)}
	case "sensevoice":
		names = []string{"model.int8.onnx", "tokens.txt"}
	case "whisper":
		names = []string{s.Encoder, s.Decoder, s.Tokens}
	case "onnx":
		names = []string{"conv_frontend.onnx", "encoder.int8.onnx", "decoder.int8.onnx", "tokenizer/vocab.json", "tokenizer/merges.txt", "tokenizer/tokenizer_config.json"}
	default:
		return fmt.Errorf("未知的模型类型")
	}
	for _, name := range names {
		path := filepath.Join(s.Folder, name)
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		if !filepath.IsLocal(name) || !strings.EqualFold(resolved, path) {
			return fmt.Errorf("模型包含重定向路径，请在文件管理器中移除")
		}
	}
	stage, err := os.MkdirTemp(base, ".uninstall-")
	if err != nil {
		return err
	}
	for i, name := range names {
		err = os.Rename(filepath.Join(s.Folder, name), filepath.Join(stage, filepath.Base(name)))
		if err != nil {
			for _, previous := range names[:i] {
				if back := os.Rename(filepath.Join(stage, filepath.Base(previous)), filepath.Join(s.Folder, previous)); back != nil {
					return fmt.Errorf("文件保存在 %s：%w", stage, back)
				}
			}
			_ = os.Remove(stage)
			return err
		}
	}
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	if s.Engine == "onnx" {
		_ = os.Remove(filepath.Join(s.Folder, "tokenizer"))
	}
	_ = os.Remove(s.Folder)
	return nil
}
