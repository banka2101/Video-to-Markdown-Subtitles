package main

import (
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

func (w *window) initModels() {
	w.settings = loadPreferences(w.root)
	if err := initHotwords(w.root); err != nil {
		w.status = err.Error()
	}
	selectedBackend.Store(w.settings.Backend)
	w.catalog = scanModels(w.root)
	if len(w.catalog) == 0 {
		w.modelDialog = true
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
	}
}

func (w *window) prepareModel() {
	if w.preparing {
		return
	}
	w.preparing = true
	w.modelError = ""
	w.status = "正在装载所选模型，完成后会保留在内存中…"
	go func() { r, err := openRecognizer(w.root); w.prepared <- preparedModel{r, err} }()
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
			w.status = "模型已就绪 · " + engineDescription()
		}
	default:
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
	for _, model := range w.catalog {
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
		deviceStatus.Store("正在检测可用推理设备…")
		selectedModel.Store(model)
		selectedBackend.Store(backend)
		w.settings.Model = id
		w.settings.Backend = backend
		_ = savePreferences(w.root, w.settings)
		w.generation++
		w.failed = false
		w.modelError = ""
		w.entries = make(map[int]caption)
		if w.player != nil {
			_ = w.player.cmd("sub-remove")
			w.waiting = false
		}
		w.prepareModel()
		return
	}
	w.status = "模型目录已变化，请重新扫描"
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
	if w.settings.Model == "" {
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
