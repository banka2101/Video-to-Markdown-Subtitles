package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type recognizer struct {
	library *syscall.DLL
	handle  uintptr
	gpu     *gpuRuntime
	cloud   *deepseekRuntime
	whisper bool
}

func openRecognizer(root string) (*recognizer, error) {
	spec, err := currentModel(root)
	if err != nil {
		return nil, err
	}
	if spec.Engine == "deepseek" {
		return openDeepSeek(root)
	}
	backend := "auto"
	if value := selectedBackend.Load(); value != nil {
		backend = value.(string)
	}
	if os.Getenv("QWENSUBTITLE_FORCE_CPU") == "1" {
		backend = "cpu"
	}
	if spec.Engine == "sensevoice" {
		return openSenseVoice(root, spec, backend)
	}
	if spec.Engine == "whisper" {
		return openWhisper(root, spec, backend)
	}
	if spec.Engine == "gguf" {
		devices := []computeDevice(nil)
		if backend != "cpu" {
			devices = probeGPUs(root)
		}
		useGPU := backend != "cpu" && len(devices) > 0
		if backend == "gpu" && !useGPU {
			return nil, fmt.Errorf("未检测到兼容 Vulkan 的 GPU；可选择自动或 CPU，并检查显卡驱动")
		}
		device := ""
		if useGPU {
			device = devices[0].ID
		}
		gpu, err := getGPU(root, useGPU, device)
		if err != nil && backend == "auto" && useGPU {
			deviceStatus.Store("GPU 初始化失败，自动改用 CPU：" + err.Error())
			gpu, err = getGPU(root, false, "")
		}
		if err != nil {
			return nil, fmt.Errorf("模型初始化失败：%w", err)
		}
		return &recognizer{gpu: gpu}, nil
	}
	if backend == "gpu" {
		return nil, fmt.Errorf("该 ONNX 模型没有兼容的 GPU 后端，请放入相应的 Qwen3-ASR GGUF+mmproj 文件，或选择 CPU")
	}
	deviceStatus.Store("CPU · Sherpa ONNX")
	engineState.Store(spec.Name + " · 正在装载")
	model, _ := filepath.Rel(root, spec.Folder)
	for _, name := range []string{"conv_frontend.onnx", "encoder.int8.onnx", "decoder.int8.onnx", "tokenizer/vocab.json"} {
		info, err := os.Stat(filepath.Join(root, model, filepath.FromSlash(name)))
		if err != nil || info.Size() == 0 {
			return nil, fmt.Errorf("Qwen3-ASR 模型缺少 %s", name)
		}
	}
	library, err := loadDLL(filepath.Join(root, "runtime", "sherpa-onnx-c-api.dll"))
	if err != nil {
		return nil, err
	}
	config := SherpaOnnxOfflineRecognizerConfig{
		feat_config:     SherpaOnnxFeatureConfig{sample_rate: sampleRate, feature_dim: 80},
		decoding_method: cstr("greedy_search"),
	}
	config.model_config.num_threads = int32(min(max(runtime.NumCPU()/2, 1), 6))
	config.model_config.provider = cstr("cpu")
	config.model_config.qwen3_asr = SherpaOnnxOfflineQwen3ASRModelConfig{
		conv_frontend:  cstr(filepath.Join(model, "conv_frontend.onnx")),
		encoder:        cstr(filepath.Join(model, "encoder.int8.onnx")),
		decoder:        cstr(filepath.Join(model, "decoder.int8.onnx")),
		tokenizer:      cstr(filepath.Join(model, "tokenizer")),
		max_total_len:  1024,
		max_new_tokens: 512,
		temperature:    0.000001,
		top_p:          0.8,
		seed:           42,
	}
	handle, _, _ := library.MustFindProc("SherpaOnnxCreateOfflineRecognizer").Call(uintptr(unsafe.Pointer(&config)))
	runtime.KeepAlive(config)
	if handle == 0 {
		_ = library.Release()
		return nil, fmt.Errorf("Qwen3-ASR 初始化失败")
	}
	engineState.Store(spec.Name)
	return &recognizer{library: library, handle: handle}, nil
}

func (r *recognizer) close() {
	if r.cloud != nil {
		r.cloud.close()
		return
	}
	if r.gpu != nil {
		return
	}
	if r.library == nil {
		return
	}
	r.library.MustFindProc("SherpaOnnxDestroyOfflineRecognizer").Call(r.handle)
	_ = r.library.Release()
}

func (r *recognizer) transcribeContext(ctx context.Context, samples []float32) (string, error) {
	if len(samples) == 0 {
		return "", nil
	}
	if r.cloud != nil {
		text, _, err := r.cloud.transcribeContext(ctx, samples, 2)
		return text, err
	}
	return r.transcribe(samples)
}

func (r *recognizer) transcribe(samples []float32) (string, error) {
	if len(samples) == 0 {
		return "", nil
	}
	if r.cloud != nil {
		text, _, err := r.cloud.transcribeContext(context.Background(), samples, 2)
		return text, err
	}
	if r.gpu != nil {
		return r.gpu.transcribe(samples)
	}
	if r.whisper && len(samples) < 27*sampleRate {
		padded := make([]float32, 27*sampleRate)
		copy(padded, samples)
		samples = padded
	}
	stream, _, _ := r.library.MustFindProc("SherpaOnnxCreateOfflineStream").Call(r.handle)
	if stream == 0 {
		return "", fmt.Errorf("无法创建识别任务")
	}
	defer r.library.MustFindProc("SherpaOnnxDestroyOfflineStream").Call(stream)
	if r.whisper {
		key, value := cstr("max_tokens_per_second"), cstr("20")
		r.library.MustFindProc("SherpaOnnxOfflineStreamSetOption").Call(stream, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)))
		runtime.KeepAlive(key)
		runtime.KeepAlive(value)
	}
	r.library.MustFindProc("SherpaOnnxAcceptWaveformOffline").Call(stream, sampleRate, uintptr(unsafe.Pointer(&samples[0])), uintptr(len(samples)))
	runtime.KeepAlive(samples)
	r.library.MustFindProc("SherpaOnnxDecodeOfflineStream").Call(r.handle, stream)
	jsonPtr, _, _ := r.library.MustFindProc("SherpaOnnxGetOfflineStreamResultAsJson").Call(stream)
	if jsonPtr == 0 {
		return "", fmt.Errorf("模型没有返回结果")
	}
	defer r.library.MustFindProc("SherpaOnnxDestroyOfflineStreamResultJson").Call(jsonPtr)
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(cstring(jsonPtr)), &result); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(result.Text), " "), nil
}

func chunkCaption(ctx context.Context, r *recognizer, root, media string, offset int) (caption, bool, error) {
	samples, err := extractAudio(ctx, root, media, offset)
	if err != nil {
		return caption{}, false, err
	}
	first, last := voiceRange(samples)
	if last == 0 {
		return caption{}, len(samples) == 0, nil
	}
	if err := ctx.Err(); err != nil {
		return caption{}, false, err
	}
	text, err := r.transcribeContext(ctx, samples[first:last])
	at := time.Duration(offset) * time.Second
	return caption{
		Start: at + time.Duration(first)*time.Second/sampleRate,
		End:   at + time.Duration(last)*time.Second/sampleRate,
		Text:  text,
	}, false, err
}
