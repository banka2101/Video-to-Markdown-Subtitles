package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const (
	deepseekModelID         = "deepseek-asr"
	defaultDeepSeekEndpoint = "https://api.deepseek.com/v1/tools/asr"
	deepseekMaxAudioSamples = 118 * sampleRate
	deepseekMaxPayloadBytes = 7 * 1024 * 1024
)

func deepseekModelSpec() modelSpec {
	return modelSpec{
		ID:     deepseekModelID,
		Name:   "DeepSeek ASR · 云端按量计费",
		Engine: "deepseek",
		Family: "deepseek",
		Folder: defaultDeepSeekEndpoint,
	}
}

func modelsWithCloud(local []modelSpec) []modelSpec {
	out := make([]modelSpec, 0, len(local)+1)
	out = append(out, local...)
	out = append(out, deepseekModelSpec())
	return out
}

type deepseekLiveProfile struct {
	Mode         string
	Partials     bool
	MinPartial   time.Duration
	Step         time.Duration
	StepLater    time.Duration
	StepLaterAt  time.Duration
	SoftWindow   time.Duration
	MicroPause   time.Duration
	MaxWindow    time.Duration
	SilenceFlush time.Duration
	MaxInFlight  int
	UseLCP2      bool
}

func liveProfileForMode(mode string) deepseekLiveProfile {
	switch mode {
	case "fast":
		// Matches local Qwen's 320ms cadence with a clause-safe 4.2-5.0s window (no 100ms consonant chopping).
		return deepseekLiveProfile{
			Mode:         "fast",
			Partials:     true,
			MinPartial:   320 * time.Millisecond,
			Step:         320 * time.Millisecond,
			StepLater:    350 * time.Millisecond,
			StepLaterAt:  2500 * time.Millisecond,
			SoftWindow:   4200 * time.Millisecond,
			MicroPause:   220 * time.Millisecond,
			MaxWindow:    5000 * time.Millisecond,
			SilenceFlush: 350 * time.Millisecond,
			MaxInFlight:  4,
			UseLCP2:      false,
		}
	case "economy":
		return deepseekLiveProfile{
			Mode:         "economy",
			Partials:     false,
			SoftWindow:   5000 * time.Millisecond,
			MicroPause:   240 * time.Millisecond,
			MaxWindow:    7500 * time.Millisecond,
			SilenceFlush: 420 * time.Millisecond,
			MaxInFlight:  2,
			UseLCP2:      false,
		}
	default:
		// Sweet-spot default ("balanced"): zero-holdback immediate display with punctuation-anchored smoothing,
		// 450->550ms cadence (~620ms word lag), and clause-safe 4.2-5.5s segmentation.
		return deepseekLiveProfile{
			Mode:         "balanced",
			Partials:     true,
			MinPartial:   450 * time.Millisecond,
			Step:         450 * time.Millisecond,
			StepLater:    550 * time.Millisecond,
			StepLaterAt:  2500 * time.Millisecond,
			SoftWindow:   4200 * time.Millisecond,
			MicroPause:   220 * time.Millisecond,
			MaxWindow:    5500 * time.Millisecond,
			SilenceFlush: 380 * time.Millisecond,
			MaxInFlight:  4,
			UseLCP2:      false,
		}
	}
}

func resolveDeepSeekKey(p preferences) string {
	if key := strings.TrimSpace(p.DeepSeekAPIKey); key != "" {
		return key
	}
	return strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
}

func resolveDeepSeekEndpoint(p preferences) string {
	raw := strings.TrimSpace(p.DeepSeekEndpoint)
	if raw == "" {
		return defaultDeepSeekEndpoint
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return defaultDeepSeekEndpoint
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "https" || (u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost")) {
		return raw
	}
	return defaultDeepSeekEndpoint
}

func maskAPIKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	if len(key) <= 10 {
		return "****"
	}
	return key[:6] + "…" + key[len(key)-4:]
}

func encodePCM16WAV(samples []float32) []byte {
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
		clamped := max(-1, min(1, sample))
		binary.LittleEndian.PutUint16(wav[44+i*2:], uint16(int16(clamped*32767)))
	}
	return wav
}

type deepseekRuntime struct {
	root     string
	apiKey   string
	endpoint string
	liveMode string
	client   *http.Client
	lastMS   atomic.Int64
	proto    atomic.Value
}

func newDeepSeekHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
		Timeout: timeout,
	}
}

func openDeepSeek(root string) (*recognizer, error) {
	prefs := loadPreferences(root)
	key := resolveDeepSeekKey(prefs)
	endpoint := resolveDeepSeekEndpoint(prefs)
	if key == "" {
		engineState.Store("DeepSeek ASR · 未配置 API Key")
		deviceStatus.Store("云端 API · 请在「模型」设置中填写 DeepSeek API Key")
		return nil, fmt.Errorf("请先在「模型」设置中填写 DeepSeek API Key")
	}
	rt := &deepseekRuntime{
		root:     root,
		apiKey:   key,
		endpoint: endpoint,
		liveMode: prefs.DeepSeekLiveMode,
		client:   newDeepSeekHTTPClient(45 * time.Second),
	}
	engineState.Store("DeepSeek ASR · 云端")
	deviceStatus.Store("云端 API · DeepSeek（免本地 GPU/CPU）")
	go rt.warmup()
	return &recognizer{cloud: rt}, nil
}

func (d *deepseekRuntime) close() {
	if d.client != nil {
		d.client.CloseIdleConnections()
	}
}

func (d *deepseekRuntime) liveProfile() deepseekLiveProfile {
	return liveProfileForMode(d.liveMode)
}

// Pre-establish TLS + HTTP/2 connection so the first speech clip avoids handshake latency.
func (d *deepseekRuntime) warmup() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "OPTIONS", d.endpoint, nil)
	if err != nil {
		return
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.Proto != "" {
		d.proto.Store(resp.Proto)
	}
}

func (d *deepseekRuntime) transcribeContext(ctx context.Context, samples []float32, retries int) (string, time.Duration, error) {
	if len(samples) == 0 {
		return "", 0, nil
	}
	if len(samples) > deepseekMaxAudioSamples {
		samples = samples[:deepseekMaxAudioSamples]
	}
	wav := encodePCM16WAV(samples)
	if len(wav) > deepseekMaxPayloadBytes {
		return "", 0, fmt.Errorf("DeepSeek ASR 单次音频超过 8 MiB 上限")
	}

	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		if attempt > 0 {
			backoff := time.Duration(attempt) * 300 * time.Millisecond
			select {
			case <-ctx.Done():
				return "", 0, ctx.Err()
			case <-time.After(backoff):
			}
		}
		text, elapsed, retryable, err := d.sendWAV(ctx, wav)
		if err == nil {
			ms := elapsed.Milliseconds()
			d.lastMS.Store(ms)
			proto, _ := d.proto.Load().(string)
			if proto != "" {
				deviceStatus.Store(fmt.Sprintf("云端 API · DeepSeek · %d ms (%s)", ms, proto))
			} else {
				deviceStatus.Store(fmt.Sprintf("云端 API · DeepSeek · %d ms", ms))
			}
			return text, elapsed, nil
		}
		lastErr = err
		if !retryable {
			return "", elapsed, err
		}
	}
	return "", 0, lastErr
}

func (d *deepseekRuntime) sendWAV(ctx context.Context, wav []byte) (string, time.Duration, bool, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", 0, false, err
	}
	if _, err := part.Write(wav); err != nil {
		return "", 0, false, err
	}
	if err := writer.Close(); err != nil {
		return "", 0, false, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", d.endpoint, &body)
	if err != nil {
		return "", 0, false, err
	}
	req.Header.Set("Authorization", "Bearer "+d.apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	started := time.Now()
	resp, err := d.client.Do(req)
	elapsed := time.Since(started)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", elapsed, false, err
		}
		return "", elapsed, true, fmt.Errorf("DeepSeek 云端请求失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.Proto != "" {
		d.proto.Store(resp.Proto)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", elapsed, true, fmt.Errorf("读取 DeepSeek 响应失败：%w", err)
	}

	if resp.StatusCode != http.StatusOK {
		detail := deepseekErrorMessage(raw)
		switch resp.StatusCode {
		case 401, 403:
			return "", elapsed, false, fmt.Errorf("DeepSeek API Key 无效或无权限（HTTP %d）", resp.StatusCode)
		case 402:
			return "", elapsed, false, fmt.Errorf("DeepSeek 账户余额不足，请充值后重试（HTTP 402）")
		case 400:
			if detail != "" {
				return "", elapsed, false, fmt.Errorf("DeepSeek 音频参数错误：%s", detail)
			}
			return "", elapsed, false, fmt.Errorf("DeepSeek 音频格式或参数错误（HTTP 400）")
		case 413:
			return "", elapsed, false, fmt.Errorf("音频片段超过 DeepSeek 8 MiB 限制（HTTP 413）")
		case 429:
			return "", elapsed, true, fmt.Errorf("DeepSeek 并发请求数达到上限，请稍后重试（HTTP 429）")
		case 503, 504:
			return "", elapsed, true, fmt.Errorf("DeepSeek 云端服务繁忙或超时（HTTP %d）", resp.StatusCode)
		default:
			retryable := resp.StatusCode >= 500
			if detail != "" {
				return "", elapsed, retryable, fmt.Errorf("DeepSeek 云端识别错误（HTTP %d）：%s", resp.StatusCode, detail)
			}
			return "", elapsed, retryable, fmt.Errorf("DeepSeek 云端识别错误（HTTP %d）", resp.StatusCode)
		}
	}

	var result struct {
		RequestID  string `json:"request_id"`
		Text       string `json:"text"`
		DurationMS int    `json:"duration_ms"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", elapsed, false, fmt.Errorf("解析 DeepSeek 响应失败：%w", err)
	}
	return strings.Join(strings.Fields(result.Text), " "), elapsed, false, nil
}

func deepseekErrorMessage(raw []byte) string {
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &body) == nil {
		if body.Error.Message != "" {
			return body.Error.Message
		}
		if body.Message != "" {
			return body.Message
		}
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 160 {
		text = text[:160] + "…"
	}
	return text
}

func testDeepSeekConnection(ctx context.Context, apiKey, endpoint string) (int64, string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return 0, "", fmt.Errorf("请先输入 DeepSeek API Key")
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultDeepSeekEndpoint
	}
	rt := &deepseekRuntime{
		apiKey:   apiKey,
		endpoint: endpoint,
		client:   newDeepSeekHTTPClient(15 * time.Second),
	}
	defer rt.close()
	// Warm TLS + HTTP/2 first so the measured ping reflects warm live-caption latency.
	rt.warmup()
	pingSamples := make([]float32, sampleRate*3/10) // 300ms silent PCM WAV
	_, elapsed, err := rt.transcribeContext(ctx, pingSamples, 0)
	if err != nil {
		return 0, "", err
	}
	proto, _ := rt.proto.Load().(string)
	return elapsed.Milliseconds(), proto, nil
}
