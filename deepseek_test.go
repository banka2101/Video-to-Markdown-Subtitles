package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeToneSamples(seconds float64, amp float32) []float32 {
	n := int(seconds * sampleRate)
	out := make([]float32, n)
	for i := range out {
		out[i] = amp * float32(math.Sin(2*math.Pi*440*float64(i)/sampleRate))
	}
	return out
}

func TestDeepSeekWAVEncodingAndClient(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test-1234567890" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid key"}}`))
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(file)
		if err != nil || len(raw) <= 44 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if sr := binary.LittleEndian.Uint32(raw[24:28]); sr != sampleRate {
			t.Errorf("unexpected sample rate %d", sr)
		}
		if bits := binary.LittleEndian.Uint16(raw[34:36]); bits != 16 {
			t.Errorf("unexpected bits per sample %d", bits)
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"request_id":  "req-1",
			"text":        "洛必达法则  微积分",
			"duration_ms": 500,
		})
	}))
	defer server.Close()

	rt := &deepseekRuntime{
		apiKey:   "sk-test-1234567890",
		endpoint: server.URL,
		liveMode: "fast",
		client:   server.Client(),
	}
	text, _, err := rt.transcribeContext(context.Background(), makeToneSamples(0.5, 0.2), 2)
	if err != nil {
		t.Fatalf("expected retry success, got %v", err)
	}
	if text != "洛必达法则 微积分" {
		t.Fatalf("unexpected text %q", text)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts (1 retry), got %d", attempts.Load())
	}

	// Auth errors must not retry.
	bad := &deepseekRuntime{apiKey: "bad", endpoint: server.URL, client: server.Client()}
	before := attempts.Load()
	if _, _, err := bad.transcribeContext(context.Background(), makeToneSamples(0.5, 0.2), 2); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected HTTP 401 error, got %v", err)
	}
	if attempts.Load() != before {
		t.Fatalf("auth failure should not reach retryable branch")
	}
}

func TestDeepSeekPreferencesRedactionAndValidation(t *testing.T) {
	root := t.TempDir()
	p := preferences{
		Model:            deepseekModelID,
		Backend:          "auto",
		FontSize:         28,
		VideoSize:        28,
		SubtitleLayout:   "overlay",
		DeepSeekAPIKey:   "sk-demo1234567890abcdef1234567890",
		DeepSeekEndpoint: "ftp://invalid.example/asr",
		DeepSeekLiveMode: "unknown",
	}
	if err := savePreferences(root, p); err != nil {
		t.Fatal(err)
	}
	loaded := loadPreferences(root)
	if loaded.DeepSeekLiveMode != "balanced" {
		t.Fatalf("invalid live mode not normalized to balanced default: %q", loaded.DeepSeekLiveMode)
	}
	if ep := resolveDeepSeekEndpoint(loaded); ep != defaultDeepSeekEndpoint {
		t.Fatalf("unsafe endpoint was not rejected: %q", ep)
	}
	redacted := loaded.redacted()
	if redacted.DeepSeekAPIKey == p.DeepSeekAPIKey || !strings.HasPrefix(redacted.DeepSeekAPIKey, "sk-dem") || !strings.HasSuffix(redacted.DeepSeekAPIKey, "7890") {
		t.Fatalf("unexpected masked key: %q", redacted.DeepSeekAPIKey)
	}
}

func TestFindMinEnergySplitFindsQuietValley(t *testing.T) {
	// 3.0s audio with loud tone except a 100ms quiet dip centered at 2.80s.
	samples := makeToneSamples(3.0, 0.25)
	valleyStart := int(2.75 * sampleRate)
	valleyEnd := int(2.85 * sampleRate)
	for i := valleyStart; i < valleyEnd; i++ {
		samples[i] = 0.0005
	}
	split := findMinEnergySplit(samples)
	if split < valleyStart || split > valleyEnd {
		t.Fatalf("split %d not inside quiet valley [%d, %d]", split, valleyStart, valleyEnd)
	}
}

func TestPunctTolerantLocalAgreementAndMonotonicLock(t *testing.T) {
	// First partial holds until second partial confirms.
	if got := stabilizeCloudDraft("", "第四。", "", true); got != "" {
		t.Fatalf("first partial should wait for confirmation, got %q", got)
	}
	// Second partial confirms shared prefix while ignoring punctuation difference (、 vs none).
	shown := stabilizeCloudDraft("放出来之后，左手右手接", "放出来之后，左手、右手接一个慢动作。", "", true)
	if shown != "放出来之后，左手、右手接" {
		t.Fatalf("unexpected agreed prefix: %q", shown)
	}
	// Third partial removes 、 and adds more words -> preserves already-displayed punctuation and appends cleanly!
	shown2 := stabilizeCloudDraft("放出来之后，左手、右手接一个慢动作。", "放出来之后，左手右手接一个慢动作，右边直接拉。", shown, true)
	if shown2 != "放出来之后，左手、右手接一个慢动作，" {
		t.Fatalf("expected monotonic punctuation-preserving append, got %q", shown2)
	}
	// Immediate mode (default balanced/fast): shows new tail immediately with punctuation anchoring and allows genuine self-corrections.
	imm1 := stabilizeCloudDraft("", "放出来之后，左手右手接。", "", false)
	if imm1 != "放出来之后，左手右手接" {
		t.Fatalf("immediate mode should emit right away, got %q", imm1)
	}
	imm2 := stabilizeCloudDraft("放出来之后，左手右手接。", "放出来之后，左手、右手接一个慢动作。", imm1, false)
	if imm2 != "放出来之后，左手右手接一个慢动作" {
		t.Fatalf("immediate mode should preserve earlier punctuation while appending tail, got %q", imm2)
	}
	imm3 := stabilizeCloudDraft("那么先来进行去阅读", "那么先来继续去阅读一下这个题目。", "那么先来进行去阅读", false)
	if imm3 != "那么先来继续去阅读一下这个题目" {
		t.Fatalf("immediate mode must not freeze on early homophone fix, got %q", imm3)
	}
	imm4 := stabilizeCloudDraft("这个题目说的是什么？", "这个题目说的是什么呢？他说", "这个题目说的是什么？", false)
	if imm4 != "这个题目说的是什么呢？他说" {
		t.Fatalf("trailing punctuation should not duplicate mid-sentence, got %q", imm4)
	}
	imm5 := stabilizeCloudDraft("他说：“这个函。”", "他说：“这个函数在。”", "他说：“这个函。”", false)
	if imm5 != "他说：“这个函数在。”" {
		t.Fatalf("closing quote should not split mid-word, got %q", imm5)
	}
}

func TestCloudDesktopRecognitionOrderingAndPromotion(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw, _ := io.ReadAll(file)
		_ = file.Close()
		calls.Add(1)
		nSamples := (len(raw) - 44) / 2
		// Distinguish clips by length:
		// ~0.5s (8000 samples): u1 partial seq1 (delayed -> must be discarded after seq2!)
		// ~0.9s (14400 samples): u1 partial seq2 (first completed partial)
		// ~1.1s (17600 samples): u1 partial seq3 (confirms prefix via LCP2, later promoted on silence!)
		// ~0.75s (12000 samples): u2 final (fast -> must commit strictly after u1!)
		text := ""
		switch {
		case nSamples < 10000:
			time.Sleep(180 * time.Millisecond)
			text = "旧片段。"
		case nSamples < 13000:
			time.Sleep(20 * time.Millisecond)
			text = "第二句完整。"
		case nSamples < 16000:
			time.Sleep(30 * time.Millisecond)
			text = "第一句完。"
		default:
			time.Sleep(40 * time.Millisecond)
			text = "第一句完整。"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "ok", "text": text, "duration_ms": nSamples * 1000 / sampleRate})
	}))
	defer server.Close()

	cloud := &deepseekRuntime{
		apiKey:   "sk-mock",
		endpoint: server.URL,
		liveMode: "balanced",
		client:   server.Client(),
	}

	u1Part1 := makeToneSamples(0.5, 0.2)
	u1Part2 := makeToneSamples(0.9, 0.2)
	u1Part3 := makeToneSamples(1.1, 0.2)
	u1FinalWithSilence := append(append([]float32(nil), u1Part3...), make([]float32, sampleRate/4)...)
	u2Final := makeToneSamples(0.75, 0.2)

	var results []desktopResult
	sendOut := func(r desktopResult) { results = append(results, r) }

	replay := func(stop <-chan struct{}, emit func(capturedAudio)) error {
		emit(capturedAudio{uttID: 1, seq: 1, partial: true, start: 0, samples: u1Part1})
		emit(capturedAudio{uttID: 1, seq: 2, partial: true, start: 0, samples: u1Part2})
		time.Sleep(80 * time.Millisecond)
		emit(capturedAudio{uttID: 1, seq: 3, partial: true, start: 0, samples: u1Part3})
		time.Sleep(90 * time.Millisecond)
		// Emit u1 final with fromSilence=true (matches u1Part3 voiced end -> promotes at 0 extra call!).
		emit(capturedAudio{uttID: 1, partial: false, fromSilence: true, start: 0, samples: u1FinalWithSilence})
		emit(capturedAudio{uttID: 2, partial: false, fromSilence: true, start: 1350 * time.Millisecond, samples: u2Final})
		return nil
	}

	runCloudDesktopRecognition(cloud, liveProfileForMode("balanced"), make(chan struct{}), sendOut, replay)

	var finals []string
	var sawImmediatePartial bool
	for _, r := range results {
		if r.err != nil {
			t.Fatalf("unexpected error: %v", r.err)
		}
		if r.partial && r.entry.Text == "第一句完整" {
			sawImmediatePartial = true
		}
		if r.partial && r.entry.Text == "旧片段" {
			t.Fatalf("stale out-of-order partial was not ignored: %+v", results)
		}
		if !r.partial && !r.finished && r.entry.Text != "" {
			finals = append(finals, r.entry.Text)
		}
	}
	if !sawImmediatePartial {
		t.Fatalf("expected immediate partial draft '第一句完整' before final, got %+v", results)
	}
	if len(finals) != 2 || finals[0] != "第一句完整。" || finals[1] != "第二句完整。" {
		t.Fatalf("expected ordered finals with preserved punctuation, got %+v", finals)
	}
	// 3 partials + 1 u2 final = 4 calls (u1 final promoted at 0 extra calls!).
	if got := calls.Load(); got != 4 {
		t.Fatalf("expected 4 HTTP calls (u1 final promoted), got %d", got)
	}
}

func TestDeepSeekLivePacedEndToEnd(t *testing.T) {
	if os.Getenv("DEEPSEEK_LIVE_TEST") != "1" {
		t.Skip("set DEEPSEEK_LIVE_TEST=1 and DEEPSEEK_API_KEY to run real DeepSeek cloud latency test")
	}
	wavPath := filepath.Join(".build", "gpu", "course-18s.wav")
	raw, err := os.ReadFile(wavPath)
	if err != nil {
		t.Skipf("sample audio missing: %v", err)
	}
	if len(raw) <= 44 {
		t.Fatal("invalid wav")
	}
	pcm := raw[44:]
	samples := make([]float32, len(pcm)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	if len(samples) > 8*sampleRate {
		samples = samples[:8*sampleRate]
	}

	root := t.TempDir()
	selectedModel.Store(deepseekModelSpec())
	r, err := openRecognizer(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	engine := make(chan *recognizer, 1)
	engine <- r

	start := time.Now()
	step1 := sampleRate * 45 / 100 // 450ms
	step2 := sampleRate * 55 / 100 // 550ms
	replay := func(stop <-chan struct{}, emit func(capturedAudio)) error {
		uttID := 1
		uttStart := 0
		lastEmit := 0
		seq := 0
		for n := step1; n <= len(samples); n += sampleRate / 20 {
			time.Sleep(time.Until(start.Add(time.Duration(n) * time.Second / sampleRate)))
			seg := samples[uttStart:n]
			if len(seg) >= sampleRate*48/10 {
				emit(capturedAudio{uttID: uttID, partial: false, start: time.Duration(uttStart) * time.Second / sampleRate, samples: append([]float32(nil), seg...)})
				uttID++
				uttStart = n
				lastEmit = n
				seq = 0
				continue
			}
			curStep := step1
			if len(seg) >= sampleRate*25/10 {
				curStep = step2
			}
			if len(seg) >= step1 && (seq == 0 || n-lastEmit >= curStep) {
				seq++
				lastEmit = n
				emit(capturedAudio{uttID: uttID, seq: seq, partial: true, start: time.Duration(uttStart) * time.Second / sampleRate, samples: append([]float32(nil), seg...)})
			}
		}
		if uttStart < len(samples) {
			emit(capturedAudio{uttID: uttID, partial: false, fromSilence: true, start: time.Duration(uttStart) * time.Second / sampleRate, samples: append([]float32(nil), samples[uttStart:]...)})
		}
		return nil
	}

	out := make(chan desktopResult, 64)
	go runDesktopRecognition(root, engine, make(chan struct{}), out, replay)

	var previews, finals int
	var firstPreview time.Duration
	var joined strings.Builder
	for res := range out {
		if res.err != nil {
			t.Fatal(res.err)
		}
		if res.finished {
			break
		}
		if res.partial {
			previews++
			if previews == 1 {
				firstPreview = time.Since(start)
				t.Logf("first preview at %s: %s", firstPreview.Round(time.Millisecond), res.entry.Text)
			} else {
				t.Logf("partial #%d at %s: %s", previews, time.Since(start).Round(time.Millisecond), res.entry.Text)
			}
		} else if res.entry.Text != "" {
			finals++
			joined.WriteString(res.entry.Text)
			t.Logf("final #%d at %s: %s", finals, time.Since(start).Round(time.Millisecond), res.entry.Text)
		}
	}
	if previews < 6 || finals < 2 {
		t.Fatalf("expected streaming previews and finals, got previews=%d finals=%d", previews, finals)
	}
	if firstPreview > 1300*time.Millisecond {
		t.Fatalf("first preview too slow: %s", firstPreview)
	}
	t.Logf("PASS: %d partials, %d finals, first preview %s, joined=%s", previews, finals, firstPreview.Round(time.Millisecond), joined.String())
}
