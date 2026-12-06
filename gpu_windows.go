package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

type gpuRuntime struct {
	cmd        *exec.Cmd
	url, token string
	client     *http.Client
	done       chan error
	log        *os.File
	job        uintptr
	root       string
	family     string
}

var gpuLock sync.Mutex
var activeGPU *gpuRuntime
var engineState atomic.Value
var shuttingDown atomic.Bool

func engineDescription() string {
	if value := engineState.Load(); value != nil {
		return value.(string)
	}
	if value := selectedModel.Load(); value != nil {
		return value.(modelSpec).Name + " · 正在准备"
	}
	return "正在准备模型"
}

func getGPU(root string, useGPU bool, device string) (*gpuRuntime, error) {
	gpuLock.Lock()
	defer gpuLock.Unlock()
	if shuttingDown.Load() {
		return nil, fmt.Errorf("软件正在退出")
	}
	if activeGPU != nil {
		return activeGPU, nil
	}
	spec, err := currentModel(root)
	if err != nil {
		return nil, err
	}
	model, projector := spec.Model, spec.Projector
	for _, path := range []string{model, projector} {
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
	}
	addr, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := addr.Addr().(*net.TCPAddr).Port
	_ = addr.Close()
	token := make([]byte, 24)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	logdir := filepath.Join(root, ".runtime", fmt.Sprintf("session-%d", os.Getpid()))
	if err := os.MkdirAll(logdir, 0755); err != nil {
		return nil, err
	}
	log, err := os.Create(filepath.Join(logdir, "gpu.log"))
	if err != nil {
		return nil, err
	}
	r := &gpuRuntime{url: fmt.Sprintf("http://127.0.0.1:%d", port), token: hex.EncodeToString(token), client: &http.Client{Timeout: 90 * time.Second}, done: make(chan error, 1), log: log}
	executable := filepath.Join(root, "runtime", "gpu", "llama-server.exe")
	r.family = spec.Family
	r.root = root
	contextSize := "2048"
	if spec.Family == "qwen3-asr" {
		contextSize = "4096"
	}
	args := []string{"-m", model, "--mmproj", projector, "--host", "127.0.0.1", "--port", fmt.Sprint(port), "--api-key", r.token, "-c", contextSize, "-np", "1", "--jinja", "--no-webui", "-lv", "4"}
	if useGPU {
		args = append(args, "-ngl", "99", "--device", device, "--mmproj-device", device)
	} else {
		args = append(args, "-ngl", "0", "--device", "none", "--mmproj-device", "none", "--no-kv-offload", "--no-op-offload")
	}
	r.cmd = exec.Command(executable, args...)
	r.cmd.Dir = root
	r.cmd.Env = portableEnvironment(logdir)
	r.cmd.Stdout, r.cmd.Stderr = log, log
	r.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	engineState.Store(spec.Name + " · 正在装载")
	if err := r.cmd.Start(); err != nil {
		_ = log.Close()
		return nil, err
	}
	// Closing the job kills the inference process even if the GUI exits unexpectedly.
	r.job = win(kernel, "CreateJobObjectW", 0, 0)
	if r.job != 0 {
		var limits [144]byte
		binary.LittleEndian.PutUint32(limits[16:20], 0x2000)
		configured := win(kernel, "SetInformationJobObject", r.job, 9, uintptr(unsafe.Pointer(&limits[0])), uintptr(len(limits)))
		process := win(kernel, "OpenProcess", 0x0101, 0, uintptr(r.cmd.Process.Pid))
		if process != 0 {
			assigned := win(kernel, "AssignProcessToJobObject", r.job, process)
			win(kernel, "CloseHandle", process)
			if configured == 0 || assigned == 0 {
				_ = r.cmd.Process.Kill()
				_ = r.cmd.Wait()
				win(kernel, "CloseHandle", r.job)
				_ = log.Close()
				return nil, fmt.Errorf("无法绑定推理进程的退出清理任务")
			}
		} else {
			_ = r.cmd.Process.Kill()
			_ = r.cmd.Wait()
			win(kernel, "CloseHandle", r.job)
			_ = log.Close()
			return nil, fmt.Errorf("无法绑定推理进程")
		}
	} else {
		_ = r.cmd.Process.Kill()
		_ = r.cmd.Wait()
		_ = log.Close()
		return nil, fmt.Errorf("无法创建推理进程清理任务")
	}
	go func() { r.done <- r.cmd.Wait(); close(r.done) }()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if shuttingDown.Load() {
			r.stop()
			return nil, fmt.Errorf("模型装载已因退出取消")
		}
		select {
		case err := <-r.done:
			r.stop()
			return nil, fmt.Errorf("推理进程启动失败：%v，请查看 %s", err, log.Name())
		default:
		}
		req, _ := http.NewRequest("GET", r.url+"/health", nil)
		req.Header.Set("Authorization", "Bearer "+r.token)
		probe := http.Client{Timeout: 700 * time.Millisecond}
		response, err := probe.Do(req)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == 200 {
				raw, _ := os.ReadFile(filepath.Join(logdir, "gpu.log"))
				layers := regexp.MustCompile(`offloaded (\d+)/(\d+) layers to GPU`).FindStringSubmatch(string(raw))
				if useGPU && (len(layers) != 3 || layers[1] != layers[2] || layers[1] == "0") {
					r.stop()
					return nil, fmt.Errorf("推理进程未启用 Vulkan GPU")
				}
				deviceName := "CPU"
				if useGPU {
					deviceName = device + " GPU"
					match := regexp.MustCompile(`using device [^ ]+ \((.+)\) \(`).FindStringSubmatch(string(raw))
					if len(match) == 2 {
						deviceName = match[1]
					}
					deviceStatus.Store("GPU · " + deviceName)
				} else if value := deviceStatus.Load(); value == nil || !strings.HasPrefix(value.(string), "GPU 初始化失败") {
					deviceStatus.Store("CPU · llama.cpp")
				}
				engineState.Store(spec.Name + " · " + deviceName)
				activeGPU = r
				return r, nil
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	r.stop()
	return nil, fmt.Errorf("GPU 模型装载超时")
}

type computeDevice struct{ ID, Name string }

func probeGPUs(root string) []computeDevice {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(root, "runtime", "gpu", "llama-server.exe"), "--list-devices")
	cmd.Dir = root
	cmd.Env = portableEnvironment(filepath.Join(root, ".runtime"))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return nil
	}
	var devices []computeDevice
	for _, match := range regexp.MustCompile(`(?m)^\s*(Vulkan\d+): (.+?) \(\d+ MiB`).FindAllStringSubmatch(string(raw), -1) {
		devices = append(devices, computeDevice{match[1], match[2]})
	}
	return devices
}

func (r *gpuRuntime) stop() {
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
	}
	if r.job != 0 {
		win(kernel, "CloseHandle", r.job)
		r.job = 0
	}
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
	}
	r.client.CloseIdleConnections()
	if r.log != nil {
		_ = r.log.Close()
	}
}

func shutdownGPU() {
	gpuLock.Lock()
	defer gpuLock.Unlock()
	if activeGPU != nil {
		activeGPU.stop()
		activeGPU = nil
	}
}

func (r *gpuRuntime) transcribe(samples []float32) (string, error) {
	wav := make([]byte, 44+len(samples)*2)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], sampleRate)
	binary.LittleEndian.PutUint32(wav[28:], sampleRate*2)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(samples)*2))
	for i, sample := range samples {
		binary.LittleEndian.PutUint16(wav[44+i*2:], uint16(int16(max(-1, min(1, sample))*32767)))
	}
	return r.request(wav)
}

func (r *gpuRuntime) request(wav []byte) (string, error) {
	content := []any{map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": base64.StdEncoding.EncodeToString(wav), "format": "wav"}}}
	context := ""
	if r.family == "qwen3-asr" {
		var err error
		context, err = hotwordPrompt(r.root, loadPreferences(r.root))
		if err != nil {
			return "", err
		}
	}
	messages := []any{map[string]any{"role": "system", "content": context}, map[string]any{"role": "user", "content": content}}
	if r.family == "gemma" {
		content = append(content, map[string]any{"type": "text", "text": "请把这段音频逐字转写为简体中文。只输出听到的原文，不解释，不总结，不翻译，不补充音频中没有的内容。"})
		messages = []any{map[string]any{"role": "user", "content": content}}
	}
	options := map[string]any{
		"temperature": 0, "max_tokens": 512, "stream": false,
		"messages": messages,
	}
	if r.family == "gemma" {
		options["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		options["max_tokens"] = 256
	}
	payload, err := json.Marshal(options)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequest("POST", r.url+"/v1/chat/completions", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.token)
	response, err := r.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("GPU 识别请求失败：%w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode != 200 {
		return "", fmt.Errorf("GPU 识别错误：%s", raw)
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("GPU 未返回识别结果")
	}
	text := result.Choices[0].Message.Content
	if _, after, ok := strings.Cut(text, "<asr_text>"); ok {
		text = after
	}
	if _, after, ok := strings.Cut(text, "<|text_sentinel|>"); ok {
		text = after
	}
	text = strings.TrimSuffix(text, "<|endoftext|>")
	return strings.TrimSpace(text), nil
}
