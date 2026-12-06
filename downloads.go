package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type downloadOffer struct {
	ID, Name, Repo, Folder, Note, Page string
	Supported                          bool
}

var downloadOffers = []downloadOffer{
	{"qwen17", "Qwen3-ASR 1.7B", "ggml-org/Qwen3-ASR-1.7B-GGUF", "qwen3-asr-gpu", "已适配 · Q8 + BF16 · 约 2.81 GB", "", true},
	{"qwen06", "Qwen3-ASR 0.6B", "ggml-org/Qwen3-ASR-0.6B-GGUF", "qwen3-asr-0.6b-gpu", "已适配 · Q8 + BF16 · 约 1.18 GB", "", true},
	{"whisper-tiny", "OpenAI Whisper Tiny", "pengzhendong/sherpa-onnx-whisper-tiny", "whisper-tiny", "已适配 · INT8 CPU · 约 104 MB · 中文准确率较低，建议优先 Qwen", "", true},
	{"whisper", "OpenAI Whisper large-v3-turbo", "pengzhendong/sherpa-onnx-whisper-turbo", "whisper-turbo", "已实测中文转写 · INT8 CPU · 约 1.04 GB；GPU 请优先选择 Qwen/Gemma", "", true},
	{"gemma", "Google Gemma 4 E2B", "ggml-org/gemma-4-E2B-it-GGUF", "gemma-4-e2b", "已实测中文转写 · Q4 + Q8 编码器 · 约 3.40 GB · 首次推理较慢", "", true},
	{"sensevoice", "SenseVoice Small", "csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17", "sensevoice-small", "INT8 CPU · 约 240 MB · 中文短片实测通过", "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17", true},
}

type modelFile struct {
	Name, Hash string
	Size       int64
}
type downloadState struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	File   string `json:"file"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Error  string `json:"error,omitempty"`
}

var downloads = struct {
	sync.Mutex
	state  downloadState
	cancel context.CancelFunc
}{}
var downloadHTTP = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second}}

func downloadSnapshot() downloadState {
	downloads.Lock()
	defer downloads.Unlock()
	return downloads.state
}
func updateDownload(fn func(*downloadState)) {
	downloads.Lock()
	defer downloads.Unlock()
	fn(&downloads.state)
}
func cancelDownload() {
	downloads.Lock()
	defer downloads.Unlock()
	if downloads.cancel != nil {
		downloads.cancel()
	}
}
func findOffer(id string) (downloadOffer, bool) {
	for _, offer := range downloadOffers {
		if offer.ID == id {
			return offer, true
		}
	}
	return downloadOffer{}, false
}
func startDownload(root, id string) error {
	offer, ok := findOffer(id)
	if !ok || offer.Repo == "" || !offer.Supported {
		return fmt.Errorf("没有可用的离线下载地址")
	}
	downloads.Lock()
	if downloads.state.Status == "downloading" || downloads.state.Status == "checking" {
		downloads.Unlock()
		return fmt.Errorf("请先等待或取消当前下载")
	}
	ctx, cancel := context.WithCancel(context.Background())
	downloads.cancel = cancel
	downloads.state = downloadState{ID: id, Status: "checking"}
	downloads.Unlock()
	go func() {
		err := fetchModel(ctx, root, offer)
		updateDownload(func(s *downloadState) {
			if err != nil {
				s.Status = "error"
				s.Error = err.Error()
				if ctx.Err() != nil {
					s.Status = "cancelled"
					s.Error = "下载已取消，可再次点击续传"
				}
			} else {
				s.Status = "complete"
			}
		})
	}()
	return nil
}
func modelManifest(ctx context.Context, offer downloadOffer) ([]modelFile, error) {
	if offer.ID == "sensevoice" {
		return []modelFile{
			{"model.int8.onnx", "c71f0ce00bec95b07744e116345e33d8cbbe08cef896382cf907bf4b51a2cd51", 239233841},
			{"tokens.txt", "f449eb28dc567533d7fa59be34e2abca8784f771850c78a47fb731a31429a1dc", 315894}}, nil
	}

	req, _ := http.NewRequestWithContext(ctx, "GET", "https://modelscope.cn/api/v1/models/"+offer.Repo+"/repo/files?Recursive=true&Revision=master", nil)
	response, err := downloadHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("魔搭文件清单请求失败 HTTP %d", response.StatusCode)
	}
	var result struct {
		Code int
		Data struct {
			Files []struct {
				Path, Type, Sha256 string
				Size               int64
			}
		}
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&result); err != nil {
		return nil, err
	}
	var files []modelFile
	haveSafe := false
	for _, file := range result.Data.Files {
		if strings.HasSuffix(file.Path, ".safetensors") {
			haveSafe = true
		}
	}
	for _, file := range result.Data.Files {
		name := file.Path
		if file.Type != "blob" || file.Size <= 0 {
			continue
		}
		if offer.Supported {
			if strings.HasPrefix(offer.ID, "whisper") {
				if !strings.HasSuffix(name, "encoder.int8.onnx") && !strings.HasSuffix(name, "decoder.int8.onnx") && !strings.HasSuffix(name, "tokens.txt") {
					continue
				}
			} else if offer.ID == "gemma" {
				if name != "gemma-4-E2B-it-Q4_0.gguf" && name != "mmproj-gemma-4-E2B-it-Q8_0.gguf" {
					continue
				}
			} else {
				if !(strings.HasSuffix(name, "-Q8_0.gguf") && !strings.HasPrefix(name, "mmproj") || strings.HasPrefix(name, "mmproj") && strings.HasSuffix(name, "-BF16.gguf")) {
					continue
				}
			}
		} else {
			ext := strings.ToLower(filepath.Ext(name))
			if ext != ".json" && ext != ".safetensors" && ext != ".txt" && ext != ".model" && ext != ".tiktoken" && !(ext == ".bin" && !haveSafe) {
				continue
			}
		}
		if len(file.Sha256) != 64 {
			return nil, fmt.Errorf("缺少 SHA256 校验信息：%s", name)
		}
		files = append(files, modelFile{name, file.Sha256, file.Size})
	}
	expected := 2
	if strings.HasPrefix(offer.ID, "whisper") {
		expected = 3
	}
	if len(files) == 0 || offer.Supported && len(files) != expected {
		return nil, fmt.Errorf("仓库文件不完整或格式已变化，未开始下载")
	}
	return files, nil
}
func safeDownloadPath(base, name string) (string, error) {
	if strings.Contains(name, "\\") || strings.Contains(name, ":") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("无效模型路径")
	}
	path := filepath.Join(base, filepath.FromSlash(name))
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("模型路径越界")
	}
	return path, nil
}
func checkModelFile(path string, file modelFile) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() != file.Size {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), file.Hash)
}
func fetchModel(ctx context.Context, root string, offer downloadOffer) error {
	files, err := modelManifest(ctx, offer)
	if err != nil {
		return err
	}
	base := filepath.Join(root, "models", ".downloads", offer.ID)
	var total int64
	for _, file := range files {
		total += file.Size
	}
	updateDownload(func(s *downloadState) { s.Total = total; s.Status = "downloading" })
	var completed int64
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		path, err := safeDownloadPath(base, file.Name)
		if err != nil {
			return err
		}
		installed, _ := safeDownloadPath(filepath.Join(root, "models", filepath.FromSlash(offer.Folder)), file.Name)
		if checkModelFile(installed, file) {
			completed += file.Size
			updateDownload(func(s *downloadState) { s.Done = completed })
			continue
		}
		if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		updateDownload(func(s *downloadState) { s.File = file.Name; s.Done = completed })
		if !checkModelFile(path, file) {
			partial := path + ".part"
			offset := int64(0)
			if info, err := os.Stat(partial); err == nil {
				offset = info.Size()
			}
			if offset >= file.Size {
				if checkModelFile(partial, file) {
					if err = os.Rename(partial, path); err != nil {
						return err
					}
					completed += file.Size
					continue
				}
				offset = 0
			}
			req, _ := http.NewRequestWithContext(ctx, "GET", downloadFileURL(offer, file.Name), nil)
			if offset > 0 {
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			}
			response, err := downloadHTTP.Do(req)
			if err != nil {
				return err
			}
			if response.StatusCode != 200 && response.StatusCode != 206 {
				response.Body.Close()
				return fmt.Errorf("下载 HTTP %d；若需要登录或许可，请先查看魔搭模型页面", response.StatusCode)
			}
			if response.StatusCode == 200 {
				offset = 0
			} else if !strings.HasPrefix(response.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", offset)) {
				response.Body.Close()
				return fmt.Errorf("续传范围不一致")
			}
			flags := os.O_CREATE | os.O_WRONLY
			if offset > 0 {
				flags |= os.O_APPEND
			} else {
				flags |= os.O_TRUNC
			}
			output, err := os.OpenFile(partial, flags, 0644)
			if err != nil {
				response.Body.Close()
				return err
			}
			n, copyErr := io.Copy(output, io.LimitReader(&downloadReader{reader: response.Body, base: completed + offset}, file.Size-offset+1))
			closeErr := output.Close()
			response.Body.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n+offset != file.Size {
				return fmt.Errorf("模型文件长度不匹配，可重新点击续传")
			}
			if !checkModelFile(partial, file) {
				_ = os.Remove(partial)
				return fmt.Errorf("SHA256 校验失败，已删除无效分片，请重新下载")
			}
			if err = os.Rename(partial, path); err != nil {
				return err
			}
		}
		completed += file.Size
		updateDownload(func(s *downloadState) { s.Done = completed })
	}
	target := filepath.Join(root, "models", filepath.FromSlash(offer.Folder))
	if err = os.MkdirAll(target, 0755); err != nil {
		return err
	}
	for _, file := range files {
		source, _ := safeDownloadPath(base, file.Name)
		dest, err := safeDownloadPath(target, file.Name)
		if err != nil {
			return err
		}
		if checkModelFile(dest, file) {
			continue
		}
		if err = os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err = os.Rename(source, dest); err != nil {
			return err
		}
	}
	return nil
}

type downloadReader struct {
	reader io.Reader
	base   int64
}

func (r *downloadReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.base += int64(n)
	updateDownload(func(s *downloadState) { s.Done = r.base })
	return n, err
}

func downloadFileURL(offer downloadOffer, name string) string {
	if offer.ID == "sensevoice" {
		repo := offer.Repo
		return "https://hf-mirror.com/" + repo + "/resolve/main/" + name + "?download=true"
	}
	return "https://modelscope.cn/api/v1/models/" + offer.Repo + "/repo?Revision=master&FilePath=" + url.QueryEscape(name)
}
