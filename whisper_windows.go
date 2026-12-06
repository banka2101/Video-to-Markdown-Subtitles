package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"
)

func openWhisper(root string, spec modelSpec, backend string) (*recognizer, error) {
	if backend == "gpu" {
		return nil, fmt.Errorf("当前 Whisper ONNX 原生适配器支持 CPU，请选择自动或 CPU；GPU 需要对应 Whisper 后端，不能借用 Qwen 的 Vulkan 流程")
	}
	library, err := loadDLL(filepath.Join(root, "runtime", "sherpa-onnx-c-api.dll"))
	if err != nil {
		return nil, err
	}
	relative, _ := filepath.Rel(root, spec.Folder)
	config := SherpaOnnxOfflineRecognizerConfig{feat_config: SherpaOnnxFeatureConfig{sample_rate: sampleRate, feature_dim: 80}, decoding_method: cstr("greedy_search")}
	if strings.Contains(strings.ToLower(spec.ID), "turbo") || strings.Contains(strings.ToLower(spec.ID), "v3") {
		config.feat_config.feature_dim = 128
	}
	config.model_config.num_threads = int32(min(max(runtime.NumCPU()/2, 1), 6))
	config.model_config.provider = cstr("cpu")
	config.model_config.tokens = cstr(filepath.Join(relative, spec.Tokens))
	config.model_config.whisper = SherpaOnnxOfflineWhisperModelConfig{encoder: cstr(filepath.Join(relative, spec.Encoder)), decoder: cstr(filepath.Join(relative, spec.Decoder)), language: cstr("zh"), task: cstr("transcribe"), tail_paddings: 300}
	engineState.Store(spec.Name + " · 正在装载")
	handle, _, _ := library.MustFindProc("SherpaOnnxCreateOfflineRecognizer").Call(uintptr(unsafe.Pointer(&config)))
	runtime.KeepAlive(config)
	if handle == 0 {
		library.Release()
		return nil, fmt.Errorf("Whisper 初始化失败，请检查 encoder、decoder 与 tokens 是否配套")
	}
	engineState.Store(spec.Name)
	deviceStatus.Store("CPU · Whisper ONNX")
	return &recognizer{library: library, handle: handle, whisper: true}, nil
}

func openSenseVoice(root string, spec modelSpec, backend string) (*recognizer, error) {
	if backend == "gpu" {
		return nil, fmt.Errorf("SenseVoice INT8 适配器使用 CPU，请选择自动或 CPU")
	}
	library, err := loadDLL(filepath.Join(root, "runtime", "sherpa-onnx-c-api.dll"))
	if err != nil {
		return nil, err
	}
	relative, _ := filepath.Rel(root, spec.Folder)
	config := SherpaOnnxOfflineRecognizerConfig{feat_config: SherpaOnnxFeatureConfig{sample_rate: sampleRate, feature_dim: 80}, decoding_method: cstr("greedy_search")}
	config.model_config.num_threads = 4
	config.model_config.provider = cstr("cpu")
	config.model_config.tokens = cstr(filepath.Join(relative, "tokens.txt"))
	config.model_config.sense_voice = SherpaOnnxOfflineSenseVoiceModelConfig{model: cstr(filepath.Join(relative, "model.int8.onnx")), language: cstr("zh"), use_itn: 1}
	handle, _, _ := library.MustFindProc("SherpaOnnxCreateOfflineRecognizer").Call(uintptr(unsafe.Pointer(&config)))
	runtime.KeepAlive(config)
	if handle == 0 {
		library.Release()
		return nil, fmt.Errorf("SenseVoice 初始化失败")
	}
	engineState.Store(spec.Name)
	deviceStatus.Store("CPU · SenseVoice ONNX")
	return &recognizer{library: library, handle: handle}, nil
}
