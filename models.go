package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
)

type modelSpec struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Engine                   string `json:"engine"`
	Folder                   string `json:"folder"`
	Model                    string `json:"-"`
	Projector                string `json:"-"`
	Family                   string `json:"family"`
	Encoder, Decoder, Tokens string `json:"-"`
}

var selectedModel atomic.Value
var selectedBackend atomic.Value
var deviceStatus atomic.Value

func scanModels(root string) []modelSpec {
	base := filepath.Join(root, "models")
	dirs, _ := os.ReadDir(base)
	var result []modelSpec
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		if strings.HasPrefix(dir.Name(), ".") || dir.Name() == "downloads" {
			continue
		}
		folder := filepath.Join(base, dir.Name())
		spec := modelSpec{ID: dir.Name(), Name: dir.Name(), Folder: folder}
		if encoder, decoder, tokens := whisperFiles(folder); encoder != "" {
			spec.Engine = "whisper"
			spec.Family = "whisper"
			spec.Name = "OpenAI Whisper · " + dir.Name() + " · INT8 CPU"
			spec.Encoder = encoder
			spec.Decoder = decoder
			spec.Tokens = tokens
			result = append(result, spec)
			continue
		}
		if strings.HasPrefix(dir.Name(), "sensevoice") && completeFiles(folder, "model.int8.onnx", "tokens.txt") {
			spec.Engine = "sensevoice"
			spec.Name = "SenseVoice Small · INT8 CPU"
			spec.Model = filepath.Join(folder, "model.int8.onnx")
			spec.Tokens = "tokens.txt"
			result = append(result, spec)
			continue
		}
		small := strings.Contains(strings.ToLower(dir.Name()), "0.6")
		label := "1.7B"
		if small {
			label = "0.6B"
		}
		if completeFiles(folder, "conv_frontend.onnx", "encoder.int8.onnx", "decoder.int8.onnx", "tokenizer/vocab.json", "tokenizer/merges.txt", "tokenizer/tokenizer_config.json") {
			spec.Engine = "onnx"
			spec.Name = "Qwen3-ASR " + label + " · INT8 · CPU"
		} else {
			files, _ := os.ReadDir(folder)
			var models, projectors []string
			for _, file := range files {
				if file.IsDir() || !strings.HasSuffix(strings.ToLower(file.Name()), ".gguf") {
					continue
				}
				if strings.HasPrefix(strings.ToLower(file.Name()), "mmproj") {
					projectors = append(projectors, file.Name())
				} else {
					models = append(models, file.Name())
				}
			}
			if len(models) != 1 || len(projectors) != 1 || !completeFiles(folder, models[0], projectors[0]) {
				continue
			}
			spec.Engine = "gguf"
			spec.Family = "qwen3-asr"
			if strings.HasPrefix(strings.ToLower(dir.Name()), "gemma") {
				spec.Family = "gemma"
			}
			spec.Model = filepath.Join(folder, models[0])
			spec.Projector = filepath.Join(folder, projectors[0])
			spec.Name = "Qwen3-ASR " + label + " · Q8 GGUF"
			if !strings.HasPrefix(dir.Name(), "qwen3-asr") {
				spec.Name = dir.Name() + " · GGUF"
			}
		}
		result = append(result, spec)
	}
	// Prefer the shared GGUF model over a second ONNX copy of the same standard variant.
	haveSmall, haveLarge := false, false
	for _, m := range result {
		if m.Engine == "gguf" && strings.HasPrefix(m.ID, "qwen3-asr") {
			if strings.Contains(m.ID, "0.6") {
				haveSmall = true
			} else {
				haveLarge = true
			}
		}
	}
	filtered := result[:0]
	for _, m := range result {
		if m.Engine == "onnx" && strings.HasPrefix(m.ID, "qwen3-asr") && ((strings.Contains(m.ID, "0.6") && haveSmall) || (!strings.Contains(m.ID, "0.6") && haveLarge)) {
			continue
		}
		filtered = append(filtered, m)
	}
	result = filtered
	sort.SliceStable(result, func(i, j int) bool {
		rank := func(m modelSpec) int {
			if m.ID == "qwen3-asr-gpu" {
				return 0
			}
			if strings.Contains(m.ID, "0.6") {
				return 1
			}
			return 2
		}
		if rank(result[i]) != rank(result[j]) {
			return rank(result[i]) < rank(result[j])
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func whisperFiles(folder string) (string, string, string) {
	files, _ := os.ReadDir(folder)
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), "encoder.int8.onnx") {
			continue
		}
		prefix := strings.TrimSuffix(file.Name(), "encoder.int8.onnx")
		decoder, tokens := prefix+"decoder.int8.onnx", prefix+"tokens.txt"
		if completeFiles(folder, file.Name(), decoder, tokens) {
			return file.Name(), decoder, tokens
		}
	}
	return "", "", ""
}

func completeFiles(dir string, names ...string) bool {
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

func currentModel(root string) (modelSpec, error) {
	if value := selectedModel.Load(); value != nil {
		if model := value.(modelSpec); model.ID != "" {
			return model, nil
		}
		return modelSpec{}, fmt.Errorf("请选择或下载识别模型")
	}
	prefs := loadPreferences(root)
	if prefs.Model == deepseekModelID {
		return deepseekModelSpec(), nil
	}
	catalog := scanModels(root)
	if len(catalog) == 0 {
		if resolveDeepSeekKey(prefs) != "" {
			return deepseekModelSpec(), nil
		}
		return modelSpec{}, fmt.Errorf("models 目录中没有完整的本地模型，也未配置 DeepSeek API Key")
	}
	return catalog[0], nil
}

type preferences struct {
	Hotwords         string   `json:"enabledHotwordProfiles,omitempty"`
	VideoSize        int      `json:"videoFontSize"`
	VideoTop         bool     `json:"videoCaptionsTop"`
	Language         string   `json:"language,omitempty"`
	Model            string   `json:"model"`
	Backend          string   `json:"backend"`
	FontSize         int32    `json:"subtitleFontSize"`
	SubtitleLayout   string   `json:"subtitleLayout"`
	OverlayBounds    [4]int32 `json:"overlayBounds"`
	DeepSeekAPIKey   string   `json:"deepseekApiKey,omitempty"`
	DeepSeekEndpoint string   `json:"deepseekEndpoint,omitempty"`
	DeepSeekLiveMode string   `json:"deepseekLiveMode,omitempty"`
}

func (p preferences) redacted() preferences {
	copyPrefs := p
	if key := resolveDeepSeekKey(p); key != "" {
		copyPrefs.DeepSeekAPIKey = maskAPIKey(key)
	}
	return copyPrefs
}

func loadPreferences(root string) preferences {
	p := preferences{FontSize: 28, SubtitleLayout: "overlay", Backend: "auto", DeepSeekLiveMode: "balanced"}
	raw, _ := os.ReadFile(filepath.Join(root, "settings.json"))
	_ = json.Unmarshal(raw, &p)
	if p.VideoSize == 0 {
		p.VideoSize = 28
	}
	p.VideoSize = max(16, min(48, p.VideoSize))
	p.FontSize = max(16, min(56, p.FontSize))
	if p.SubtitleLayout != "separate" {
		p.SubtitleLayout = "overlay"
	}
	if p.Backend != "gpu" && p.Backend != "cpu" {
		p.Backend = "auto"
	}
	if p.DeepSeekLiveMode != "fast" && p.DeepSeekLiveMode != "economy" {
		p.DeepSeekLiveMode = "balanced"
	}
	return p
}

func savePreferences(root string, p preferences) error {
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(root, "settings.json")
	if err = os.WriteFile(path+".new", raw, 0644); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
