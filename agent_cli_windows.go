package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type agentRequest struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Options map[string]string `json:"options"`
}

var invocationDir string

type agentResponse struct {
	Version int    `json:"version"`
	OK      bool   `json:"ok"`
	Data    any    `json:"data,omitempty"`
	Code    string `json:"code,omitempty"`
	Error   string `json:"error,omitempty"`
}

func agentOK(data any) agentResponse { return agentResponse{Version: 1, OK: true, Data: data} }
func agentError(code string, err error) agentResponse {
	return agentResponse{Version: 1, Code: code, Error: err.Error()}
}

func parseAgentArgs(args []string) (agentRequest, error) {
	req := agentRequest{Command: "help", Options: map[string]string{}}
	if len(args) == 0 {
		return req, nil
	}
	req.Command = args[0]
	allowed := map[string]bool{"model": true, "backend": true, "format": true, "instance": true, "limit": true, "max-seconds": true}
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "--") {
			key, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			if !allowed[key] {
				return req, fmt.Errorf("未知选项 --%s", key)
			}
			if !hasValue {
				i++
				if i >= len(args) {
					return req, fmt.Errorf("--%s 缺少值", key)
				}
				value = args[i]
			}
			req.Options[key] = value
		} else {
			req.Args = append(req.Args, arg)
		}
	}
	return req, nil
}

func runAgentCLI(root string, args []string) int {
	response := func() agentResponse {
		req, err := parseAgentArgs(args)
		if err != nil {
			return agentError("invalid_arguments", err)
		}
		if len(req.Args) > 0 && (req.Command == "open" || req.Command == "transcribe" || req.Command == "batch" || req.Command == "batch-ui") && !filepath.IsAbs(req.Args[0]) && invocationDir != "" {
			req.Args[0] = filepath.Join(invocationDir, req.Args[0])
		}
		switch req.Command {
		case "help":
			return agentOK(map[string]any{"usage": "VideoToMarkdown.exe --cli COMMAND [ARGS] [OPTIONS]", "commands": []string{"help", "models", "devices", "instances", "status", "transcript [--limit 200]", "transcribe FILE [--model ID] [--backend auto|gpu|cpu] [--format md|srt|both] [--max-seconds N]", "batch FOLDER [--model ID] [--backend auto|gpu|cpu] [--format md|srt|both]", "open FILE", "play", "pause", "seek SECONDS", "unload", "export md|srt|both", "model ID [--backend auto|gpu|cpu]", "subtitles start|stop", "overlay show|hide|font N|bounds X Y WIDTH HEIGHT", "layout overlay|separate", "fullscreen enter|exit", "batch-ui FOLDER", "close"}, "instance": "GUI commands accept --instance PID; default is the newest running instance in this portable directory", "output": "One JSON object; version=1; exit 0 on success, 1 on error. No GUI is created for headless commands."})
		case "models":
			return agentOK(map[string]any{"models": modelsWithCloud(scanModels(root)), "preferences": loadPreferences(root).redacted(), "backends": []string{"auto", "gpu", "cpu"}})
		case "devices":
			return agentOK(map[string]any{"gpuDevices": probeGPUs(root), "cpu": true, "dxgiAdapters": gpuNames()})
		case "instances":
			instances := make([]map[string]any, 0)
			for _, instance := range agentInstances(root) {
				instances = append(instances, map[string]any{"pid": instance.PID, "started": instance.Started, "executable": instance.Executable})
			}
			return agentOK(instances)
		case "transcribe", "batch":
			return agentTranscribe(root, req)
		default:
			known := map[string]bool{"status": true, "transcript": true, "open": true, "play": true, "pause": true, "seek": true, "unload": true, "export": true, "model": true, "subtitles": true, "overlay": true, "layout": true, "fullscreen": true, "batch-ui": true, "close": true}
			known["downloads"] = true
			known["download"] = true
			known["cancel-download"] = true
			if !known[req.Command] {
				return agentError("unknown_command", fmt.Errorf("未知命令 %q；使用 --cli help 查看", req.Command))
			}
			response, err := sendAgentRequest(root, req)
			if err != nil {
				return agentError("ipc_unavailable", err)
			}
			return response
		}
	}()
	_ = json.NewEncoder(os.Stdout).Encode(response)
	if response.OK {
		return 0
	}
	return 1
}

func agentTranscribe(root string, req agentRequest) agentResponse {
	if len(req.Args) != 1 {
		return agentError("invalid_arguments", fmt.Errorf("%s 需要一个本地文件或文件夹路径", req.Command))
	}
	backend := req.Options["backend"]
	if backend == "" {
		backend = loadPreferences(root).Backend
	}
	if backend != "auto" && backend != "gpu" && backend != "cpu" {
		return agentError("invalid_backend", fmt.Errorf("backend 只能是 auto、gpu、cpu"))
	}
	catalog := modelsWithCloud(scanModels(root))
	id := req.Options["model"]
	if id == "" {
		id = loadPreferences(root).Model
	}
	if id == "" && len(catalog) > 0 {
		id = catalog[0].ID
	}
	found := false
	for _, model := range catalog {
		if model.ID == id || id == "0.6B" && model.ID == "qwen3-asr-0.6b-gpu" || id == "1.7B" && model.ID == "qwen3-asr-gpu" || (strings.EqualFold(id, "deepseek") && model.ID == deepseekModelID) {
			selectedModel.Store(model)
			found = true
			break
		}
	}
	if !found {
		if req.Options["model"] == "" && len(catalog) > 0 {
			selectedModel.Store(catalog[0])
			found = true
		}
	}
	if !found {
		return agentError("model_not_found", fmt.Errorf("模型 %q 不存在或文件不完整；先运行 --cli models", id))
	}
	selectedBackend.Store(backend)
	format := req.Options["format"]
	if format == "" {
		format = "both"
	}
	if format != "md" && format != "srt" && format != "both" {
		return agentError("invalid_format", fmt.Errorf("format 只能是 md、srt、both"))
	}
	limit := 0
	if value := req.Options["max-seconds"]; value != "" {
		var err error
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 {
			return agentError("invalid_arguments", fmt.Errorf("max-seconds 必须为正整数"))
		}
	}
	var files []string
	if req.Command == "batch" {
		var err error
		files, err = folderVideos(req.Args[0])
		if err != nil {
			return agentError("invalid_media", err)
		}
	} else {
		file, err := localMedia(req.Args[0])
		if err != nil {
			return agentError("invalid_media", err)
		}
		files = []string{file}
	}
	started := time.Now()
	r, err := openRecognizer(root)
	if err != nil {
		return agentError("model_load_failed", err)
	}
	defer r.close()
	defer shutdownGPU()
	loadMS := time.Since(started).Milliseconds()
	var outputs []map[string]any
	for _, file := range files {
		entries, seconds, err := transcribeAgentFile(root, r, file, limit)
		if err != nil {
			return agentError("transcription_failed", fmt.Errorf("%s: %w", filepath.Base(file), err))
		}
		output := map[string]any{"input": file, "segments": len(entries), "processedSeconds": seconds}
		if len(entries) > 0 {
			for _, kind := range []string{"md", "srt"} {
				if format != "both" && format != kind {
					continue
				}
				path, err := exportCaptions(root, file, entries, kind == "md")
				if err != nil {
					return agentError("export_failed", err)
				}
				output[kind] = path
			}
		} else {
			output["note"] = "未检测到可识别的语音"
		}
		outputs = append(outputs, output)
	}
	return agentOK(map[string]any{"model": engineDescription(), "requestedBackend": backend, "device": deviceDescription(), "modelLoadMilliseconds": loadMS, "totalMilliseconds": time.Since(started).Milliseconds(), "files": outputs})
}

func transcribeAgentFile(root string, r *recognizer, file string, limit int) ([]caption, float64, error) {
	if r.cloud != nil {
		return transcribeCloudFile(context.Background(), root, r, file, limit, 6)
	}
	var entries []caption
	var seconds float64
	for offset := 0; limit == 0 || offset < limit; offset += chunkSeconds {
		samples, err := extractAudio(context.Background(), root, file, offset)
		if err != nil {
			return nil, seconds, err
		}
		if len(samples) == 0 {
			break
		}
		if limit > 0 {
			samples = samples[:min(len(samples), (limit-offset)*sampleRate)]
		}
		seconds = float64(offset) + float64(len(samples))/sampleRate
		first, last := voiceRange(samples)
		if last == 0 {
			continue
		}
		text, err := r.transcribe(samples[first:last])
		if err != nil {
			return nil, seconds, err
		}
		if text != "" {
			origin := time.Duration(offset) * time.Second
			entries = append(entries, caption{Start: origin + time.Duration(first)*time.Second/sampleRate, End: origin + time.Duration(last)*time.Second/sampleRate, Text: text})
		}
	}
	return entries, seconds, nil
}

func transcribeCloudFile(ctx context.Context, root string, r *recognizer, file string, limit, workers int) ([]caption, float64, error) {
	type task struct {
		offset      int
		first, last int
		samples     []float32
	}
	var tasks []task
	var seconds float64
	for offset := 0; limit == 0 || offset < limit; offset += chunkSeconds {
		samples, err := extractAudio(ctx, root, file, offset)
		if err != nil {
			return nil, seconds, err
		}
		if len(samples) == 0 {
			break
		}
		if limit > 0 {
			samples = samples[:min(len(samples), (limit-offset)*sampleRate)]
		}
		seconds = float64(offset) + float64(len(samples))/sampleRate
		first, last := voiceRange(samples)
		if last == 0 {
			continue
		}
		tasks = append(tasks, task{offset: offset, first: first, last: last, samples: samples[first:last]})
	}
	if len(tasks) == 0 {
		return nil, seconds, nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan task, len(tasks))
	for _, t := range tasks {
		jobs <- t
	}
	close(jobs)

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		entries  []caption
		firstErr error
	)
	workerCount := min(max(1, workers), len(tasks))
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				if runCtx.Err() != nil {
					return
				}
				text, err := r.transcribeContext(runCtx, t.samples)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					mu.Unlock()
					return
				}
				if text != "" {
					origin := time.Duration(t.offset) * time.Second
					entry := caption{
						Start: origin + time.Duration(t.first)*time.Second/sampleRate,
						End:   origin + time.Duration(t.last)*time.Second/sampleRate,
						Text:  text,
					}
					mu.Lock()
					entries = append(entries, entry)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, seconds, firstErr
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Start < entries[j].Start })
	return entries, seconds, nil
}
