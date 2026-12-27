package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unsafe"
)

const previewSamples = sampleRate * 32 / 100

const desktopChunk = 5 * time.Second

type capturedAudio struct {
	uttID       int
	seq         int
	partial     bool
	fromSilence bool
	start       time.Duration
	samples     []float32
}

type liveCaptureConfig struct {
	partials           bool
	minPartialSamples  int
	stepSamples        int
	stepLaterSamples   int
	stepLaterAtSamples int
	softWindow         time.Duration
	microPause         time.Duration
	maxWindow          time.Duration
	silenceFlush       time.Duration
	smartSplit         bool
}

func defaultLocalCaptureConfig() liveCaptureConfig {
	return liveCaptureConfig{
		partials:           true,
		minPartialSamples:  previewSamples,
		stepSamples:        previewSamples,
		stepLaterSamples:   previewSamples,
		stepLaterAtSamples: sampleRate * 60,
		softWindow:         desktopChunk,
		microPause:         0,
		maxWindow:          desktopChunk,
		silenceFlush:       500 * time.Millisecond,
		smartSplit:         false,
	}
}

func cloudCaptureConfig(profile deepseekLiveProfile) liveCaptureConfig {
	minPartial := 0
	step := 0
	stepLater := 0
	stepLaterAt := sampleRate * 60
	if profile.Partials && profile.Step > 0 {
		step = int(profile.Step * sampleRate / time.Second)
		minPartial = step
		if profile.MinPartial > 0 {
			minPartial = int(profile.MinPartial * sampleRate / time.Second)
		}
		stepLater = step
		if profile.StepLater > 0 {
			stepLater = int(profile.StepLater * sampleRate / time.Second)
		}
		if profile.StepLaterAt > 0 {
			stepLaterAt = int(profile.StepLaterAt * sampleRate / time.Second)
		}
	}
	return liveCaptureConfig{
		partials:           profile.Partials,
		minPartialSamples:  minPartial,
		stepSamples:        step,
		stepLaterSamples:   stepLater,
		stepLaterAtSamples: stepLaterAt,
		softWindow:         profile.SoftWindow,
		microPause:         profile.MicroPause,
		maxWindow:          profile.MaxWindow,
		silenceFlush:       profile.SilenceFlush,
		smartSplit:         true,
	}
}

func rawVoiceEnd(samples []float32) int {
	const frame = sampleRate / 50
	last := 0
	for start := 0; start < len(samples); start += frame {
		end := min(start+frame, len(samples))
		var energy float32
		for _, value := range samples[start:end] {
			energy += value * value
		}
		if energy/float32(end-start) >= 0.000025 {
			last = end
		}
	}
	return last
}

func hasVoiceEnergy(samples []float32) bool {
	if len(samples) == 0 {
		return false
	}
	const frame = sampleRate / 50
	for start := 0; start < len(samples); start += frame {
		end := min(start+frame, len(samples))
		var energy float32
		for _, value := range samples[start:end] {
			energy += value * value
		}
		if energy/float32(end-start) >= 0.000025 {
			return true
		}
	}
	return false
}

// Find the lowest-energy 100ms dip near the tail to avoid splitting mid-syllable.
func findMinEnergySplit(samples []float32) int {
	const win = sampleRate * 100 / 1000
	const step = sampleRate / 100
	tail := min(len(samples), sampleRate*700/1000)
	startIdx := len(samples) - tail
	if startIdx+win >= len(samples) {
		return len(samples)
	}
	bestPos := len(samples)
	bestEnergy := float32(1e9)
	for i := startIdx; i < len(samples)-win; i += step {
		var energy float32
		for _, v := range samples[i : i+win] {
			energy += v * v
		}
		if energy < bestEnergy {
			bestEnergy = energy
			bestPos = i + win/2
		}
	}
	return bestPos
}

func formatPartialDraft(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasSuffix(text, "。") && !strings.HasSuffix(text, "。。") {
		return strings.TrimSuffix(text, "。")
	}
	return text
}

func isCaptionPunct(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '，', '。', '？', '！', '、', '；', '：', '“', '”', '‘', '’', '（', '）', '(', ')', '[', ']', '【', '】', ',', '.', '?', '!', ';', ':', '\'', '"', '—', '…', '-':
		return true
	}
	return false
}

func normCaptionContent(s string) []rune {
	var out []rune
	for _, r := range s {
		if !isCaptionPunct(r) {
			out = append(out, unicode.ToLower(r))
		}
	}
	return out
}

// Punctuation-tolerant LocalAgreement-2: find the longest common content prefix between
// two consecutive partials and return the corresponding slice of currText.
func agreedPrefixPunctTolerant(prevText, currText string) string {
	type indexedRune struct {
		r   rune
		end int
	}
	extract := func(s string) []indexedRune {
		var res []indexedRune
		for i, r := range s {
			if !isCaptionPunct(r) {
				res = append(res, indexedRune{r: unicode.ToLower(r), end: i + len(string(r))})
			}
		}
		return res
	}
	a, b := extract(prevText), extract(currText)
	k := 0
	for k < len(a) && k < len(b) && a[k].r == b[k].r {
		k++
	}
	if k == 0 {
		return ""
	}
	endByte := b[k-1].end
	// Keep natural mid-sentence clause punctuation right after the confirmed char, excluding dangling 。.
	if endByte < len(currText) {
		for _, r := range currText[endByte:] {
			switch r {
			case '，', '？', '！', '、', '；', '：':
				endByte += len(string(r))
			}
			break
		}
	}
	return formatPartialDraft(currText[:endByte])
}

func splicePreservingPrefix(prevShown, nextText string, prefixContentLen int) string {
	prevEnd := len(prevShown)
	prevCount := 0
	for i, r := range prevShown {
		if !isCaptionPunct(r) {
			prevCount++
			if prevCount == prefixContentLen {
				prevEnd = i + len(string(r))
				break
			}
		}
	}
	nextCut := 0
	nextCount := 0
	for i, r := range nextText {
		if !isCaptionPunct(r) {
			nextCount++
			if nextCount == prefixContentLen {
				nextCut = i + len(string(r))
				break
			}
		}
	}
	return prevShown[:prevEnd] + nextText[nextCut:]
}

func stabilizeCloudDraft(prevRaw, currRaw, prevShown string, useLCP2 bool) string {
	cand := formatPartialDraft(currRaw)
	if !useLCP2 {
		// Immediate zero-holdback display: keep earlier internal punctuation stable when content prefix matches,
		// always emit newly spoken words immediately, and allow genuine homophone self-corrections.
		if prevShown == "" || cand == "" {
			return cand
		}
		shownContent := normCaptionContent(prevShown)
		candContent := normCaptionContent(cand)
		if len(shownContent) > 0 && len(candContent) >= len(shownContent) {
			prefixMatch := true
			for i := range shownContent {
				if candContent[i] != shownContent[i] {
					prefixMatch = false
					break
				}
			}
			if prefixMatch {
				if len(candContent) == len(shownContent) {
					return prevShown
				}
				return splicePreservingPrefix(prevShown, cand, len(shownContent))
			}
		}
		return cand
	}
	if prevRaw == "" {
		return prevShown
	}
	agreed := agreedPrefixPunctTolerant(prevRaw, currRaw)
	if agreed == "" {
		return prevShown
	}
	shownContent := normCaptionContent(prevShown)
	agreedContent := normCaptionContent(agreed)
	if len(agreedContent) < len(shownContent) {
		return prevShown
	}
	if len(shownContent) > 0 && len(agreedContent) >= len(shownContent) {
		prefixMatch := true
		for i := range shownContent {
			if agreedContent[i] != shownContent[i] {
				prefixMatch = false
				break
			}
		}
		if prefixMatch {
			if len(agreedContent) == len(shownContent) {
				return prevShown
			}
			return splicePreservingPrefix(prevShown, agreed, len(shownContent))
		}
	}
	return agreed
}

func checkAudio(hr uintptr, step string) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s失败（0x%08X）", step, uint32(hr))
	}
	return nil
}

// Read the default speaker/headphone endpoint in WASAPI shared loopback mode.
func captureDesktop(stop <-chan struct{}, send func(capturedAudio)) error {
	return captureDesktopConfigured(stop, defaultLocalCaptureConfig(), send)
}

func captureDesktopConfigured(stop <-chan struct{}, cfg liveCaptureConfig, send func(capturedAudio)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL("ole32.dll")
	if err := checkAudio(win(ole, "CoInitializeEx", 0, 0), "初始化系统音频"); err != nil {
		return err
	}
	defer win(ole, "CoUninitialize")
	enumeratorClass := syscall.GUID{Data1: 0xbcde0395, Data2: 0xe52f, Data3: 0x467c, Data4: [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	enumeratorID := syscall.GUID{Data1: 0xa95664d2, Data2: 0x9614, Data3: 0x4f35, Data4: [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	clientID := syscall.GUID{Data1: 0x1cb9ad4c, Data2: 0xdbfa, Data3: 0x4c32, Data4: [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	captureID := syscall.GUID{Data1: 0xc8adbd64, Data2: 0xe71e, Data3: 0x48a0, Data4: [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}
	var enumerator, device, client, capture *comObject
	if err := checkAudio(win(ole, "CoCreateInstance", uintptr(unsafe.Pointer(&enumeratorClass)), 0, 23, uintptr(unsafe.Pointer(&enumeratorID)), uintptr(unsafe.Pointer(&enumerator))), "查找音频设备"); err != nil {
		return err
	}
	defer enumerator.call(2)
	if err := checkAudio(enumerator.call(4, 0, 1, uintptr(unsafe.Pointer(&device))), "打开默认声音输出"); err != nil {
		return err
	}
	defer device.call(2)
	if err := checkAudio(device.call(3, uintptr(unsafe.Pointer(&clientID)), 23, 0, uintptr(unsafe.Pointer(&client))), "打开 WASAPI"); err != nil {
		return err
	}
	defer client.call(2)
	// WAVEFORMATEX is packed. Request mono PCM and let the shared audio engine resample.
	format := [18]byte{0: 1, 2: 1, 4: 0x80, 5: 0x3e, 9: 0x7d, 12: 2, 14: 16}
	const flags = 0x00020000 | 0x80000000 | 0x08000000
	if err := checkAudio(client.call(3, 0, flags, 1000000, 0, uintptr(unsafe.Pointer(&format[0])), 0), "启用系统声音环回"); err != nil {
		return err
	}
	if err := checkAudio(client.call(14, uintptr(unsafe.Pointer(&captureID)), uintptr(unsafe.Pointer(&capture))), "创建音频采集"); err != nil {
		return err
	}
	defer capture.call(2)
	if err := checkAudio(client.call(10), "开始系统声音采集"); err != nil {
		return err
	}
	defer client.call(11)

	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	origin := time.Now()
	var start time.Duration
	var samples []float32
	previewAt := 0
	uttID := 1
	seq := 0
	var lastPacket time.Time
	windowStarted := origin

	silenceSamples := max(sampleRate/5, int(cfg.silenceFlush*sampleRate/time.Second))
	minUtteranceSamples := max(silenceSamples, sampleRate*45/100)
	softSamples := int(cfg.softWindow * sampleRate / time.Second)
	maxSamples := int(cfg.maxWindow * sampleRate / time.Second)
	microPauseSamples := int(cfg.microPause * sampleRate / time.Second)

	flush := func(splitAt int, fromSilence bool) {
		if len(samples) == 0 {
			return
		}
		if splitAt <= 0 || splitAt > len(samples) {
			splitAt = len(samples)
		}
		chunk := append([]float32(nil), samples[:splitAt]...)
		rem := append([]float32(nil), samples[splitAt:]...)
		send(capturedAudio{uttID: uttID, fromSilence: fromSilence, start: start, samples: chunk})
		uttID++
		seq = 0
		if len(rem) > 0 {
			start += time.Duration(splitAt) * time.Second / sampleRate
			samples = rem
			previewAt = 0
		} else {
			samples = nil
			previewAt = 0
		}
	}

	const preRollSamples = sampleRate / 10 // 100ms pre-roll before speech onset
	for {
		select {
		case <-stop:
			flush(len(samples), true)
			return nil
		case tick := <-ticker.C:
			// Continuously trim leading pure silence so utterances start right at speech onset (no lag).
			if cfg.smartSplit && len(samples) > preRollSamples*2 && !hasVoiceEnergy(samples) {
				drop := len(samples) - preRollSamples
				samples = append([]float32(nil), samples[drop:]...)
				start += time.Duration(drop) * time.Second / sampleRate
				previewAt = 0
				windowStarted = tick
				break
			}
			quiet := false
			if len(samples) >= minUtteranceSamples {
				if cfg.smartSplit {
					quiet = !hasVoiceEnergy(samples[len(samples)-silenceSamples:])
				} else {
					_, end := voiceRange(samples[len(samples)-silenceSamples:])
					quiet = end == 0
				}
			}
			microPause := cfg.smartSplit && microPauseSamples > 0 && len(samples) >= softSamples && len(samples) >= microPauseSamples && !hasVoiceEnergy(samples[len(samples)-microPauseSamples:])
			overMax := len(samples) >= maxSamples || (!cfg.smartSplit && tick.Sub(windowStarted) >= cfg.maxWindow)
			packetGap := len(samples) >= minUtteranceSamples && !lastPacket.IsZero() && tick.Sub(lastPacket) > 350*time.Millisecond

			if overMax || quiet || microPause || packetGap {
				splitAt := len(samples)
				if cfg.smartSplit && overMax && !quiet && !microPause && !packetGap {
					splitAt = findMinEnergySplit(samples)
				}
				flush(splitAt, quiet || packetGap)
				windowStarted = tick
			} else if cfg.partials && cfg.stepSamples > 0 && len(samples) >= cfg.minPartialSamples {
				curStep := cfg.stepSamples
				if cfg.stepLaterSamples > 0 && len(samples) >= cfg.stepLaterAtSamples {
					curStep = cfg.stepLaterSamples
				}
				if previewAt == 0 || len(samples)-previewAt >= curStep {
					newSlice := samples[previewAt:]
					shouldSend := false
					if cfg.smartSplit {
						_, end := voiceRange(samples)
						shouldSend = end != 0 && hasVoiceEnergy(newSlice)
					} else {
						_, end := voiceRange(samples)
						shouldSend = end != 0
					}
					if shouldSend {
						previewAt = len(samples)
						seq++
						send(capturedAudio{uttID: uttID, seq: seq, start: start, samples: append([]float32(nil), samples...), partial: true})
					} else if previewAt > 0 {
						previewAt = len(samples)
					}
				}
			}
		}
		for {
			var available uint32
			if err := checkAudio(capture.call(5, uintptr(unsafe.Pointer(&available))), "检测输出音频"); err != nil {
				return err
			}
			if available == 0 {
				break
			}
			var data *int16
			var frames, status uint32
			if err := checkAudio(capture.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&status)), 0, 0), "读取输出音频"); err != nil {
				return err
			}
			lastPacket = time.Now()
			if len(samples) == 0 {
				start = max(time.Since(origin)-time.Duration(frames)*time.Second/sampleRate, 0)
				windowStarted = lastPacket
			}
			if status&1 != 0 && len(samples) > 0 {
				flush(len(samples), false)
				start = max(time.Since(origin)-time.Duration(frames)*time.Second/sampleRate, 0)
				windowStarted = lastPacket
			}
			if data != nil && status&2 == 0 {
				for _, sample := range unsafe.Slice(data, int(frames)) {
					samples = append(samples, float32(sample)/32768)
				}
			} else {
				samples = append(samples, make([]float32, frames)...)
			}
			if err := checkAudio(capture.call(4, uintptr(frames)), "释放音频缓冲"); err != nil {
				return err
			}
		}
	}
}

type desktopResult struct {
	entry    caption
	err      error
	finished bool
	partial  bool
}

func transcribeDesktop(root string, reusable chan *recognizer, stop <-chan struct{}, out chan<- desktopResult) {
	transcribeDesktopNotify(root, reusable, stop, out, nil)
}

func transcribeDesktopNotify(root string, reusable chan *recognizer, stop <-chan struct{}, out chan<- desktopResult, notify func()) {
	runDesktopRecognitionNotify(root, reusable, stop, out, nil, notify)
}

func runDesktopRecognition(root string, reusable chan *recognizer, stop <-chan struct{}, out chan<- desktopResult, capture func(<-chan struct{}, func(capturedAudio)) error) {
	runDesktopRecognitionNotify(root, reusable, stop, out, capture, nil)
}

func runDesktopRecognitionNotify(root string, reusable chan *recognizer, stop <-chan struct{}, out chan<- desktopResult, capture func(<-chan struct{}, func(capturedAudio)) error, notify func()) {
	sendOut := func(res desktopResult) {
		out <- res
		if notify != nil {
			notify()
		}
	}
	var r *recognizer
	var err error
	select {
	case r = <-reusable:
	default:
		r, err = openRecognizer(root)
	}
	if err != nil {
		sendOut(desktopResult{err: err, finished: true})
		return
	}
	defer func() { reusable <- r }()

	if r.cloud != nil {
		profile := r.cloud.liveProfile()
		if capture == nil {
			cfg := cloudCaptureConfig(profile)
			capture = func(stop <-chan struct{}, send func(capturedAudio)) error {
				return captureDesktopConfigured(stop, cfg, send)
			}
		}
		runCloudDesktopRecognition(r.cloud, profile, stop, sendOut, capture)
		return
	}

	if capture == nil {
		capture = captureDesktop
	}

	audio := make(chan capturedAudio, 1)
	previews := make(chan capturedAudio, 1)
	captureErr := make(chan error, 1)
	go func() {
		captureErr <- capture(stop, func(part capturedAudio) {
			queue := audio
			if part.partial {
				queue = previews
			}
			// Keep the newest preview independently of completed phrases.
			select {
			case queue <- part:
			default:
				select {
				case <-queue:
				default:
				}
				queue <- part
			}
		})
		close(audio)
	}()

	var finalStart time.Duration = -1
	for {
		var part capturedAudio
		var ok bool
		select {
		case part, ok = <-audio:
		default:
			select {
			case part, ok = <-audio:
			case part, ok = <-previews:
			}
		}
		if !ok {
			break
		}
		if part.partial && part.start <= finalStart {
			continue
		}
		if !part.partial {
			finalStart = part.start
		}

		first, last := voiceRange(part.samples)
		if last == 0 {
			continue
		}
		text, err := r.transcribe(part.samples[first:last])
		if err != nil {
			sendOut(desktopResult{err: err, finished: true})
			return
		}
		if text != "" || !part.partial {
			sendOut(desktopResult{partial: part.partial, entry: caption{
				Start: part.start + time.Duration(first)*time.Second/sampleRate,
				End:   part.start + time.Duration(last)*time.Second/sampleRate,
				Text:  text,
			}})
		}
	}
	sendOut(desktopResult{err: <-captureErr, finished: true})
}

type cloudDraftState struct {
	seq         int
	voicedEnd   int
	rawText     string
	displayText string
}

type cloudFinalState struct {
	entry caption
}

// Pipelined concurrent live recognition over HTTP/2 for DeepSeek Cloud ASR.
// Partials run concurrently without head-of-line blocking, stale responses are discarded
// by sequence number, quiet flushes promote matching partials at zero extra latency/cost,
// and finalized utterances commit strictly in chronological order.
func runCloudDesktopRecognition(cloud *deepseekRuntime, profile deepseekLiveProfile, stop <-chan struct{}, sendOut func(desktopResult), capture func(<-chan struct{}, func(capturedAudio)) error) {
	go cloud.warmup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	partialCtx, cancelPartials := context.WithCancel(ctx)
	defer cancelPartials()

	maxInFlight := max(1, profile.MaxInFlight)
	partialSem := make(chan struct{}, maxInFlight)
	finalSem := make(chan struct{}, maxInFlight+2)

	var (
		mu              sync.Mutex
		wg              sync.WaitGroup
		nextCommitID    = 1
		maxSeenID       = 0
		syntheticUttID  = 1
		syntheticSeq    = 0
		drafts          = map[int]cloudDraftState{}
		finals          = map[int]cloudFinalState{}
		lastEmitted     string
		fatalErr        error
		consecutiveErrs int
	)

	isFatalCloudErr := func(err error) bool {
		if err == nil || errors.Is(err, context.Canceled) {
			return false
		}
		msg := err.Error()
		return strings.Contains(msg, "HTTP 401") || strings.Contains(msg, "HTTP 402") || strings.Contains(msg, "HTTP 403")
	}

	emitLocked := func() {
		if fatalErr != nil {
			return
		}
		committedAny := false
		for {
			final, ok := finals[nextCommitID]
			if !ok {
				break
			}
			delete(finals, nextCommitID)
			delete(drafts, nextCommitID)
			nextCommitID++
			if final.entry.Text != "" {
				sendOut(desktopResult{partial: false, entry: final.entry})
				committedAny = true
			}
		}
		var parts []string
		for id := nextCommitID; id <= maxSeenID; id++ {
			if d, ok := drafts[id]; ok && d.displayText != "" {
				parts = append(parts, d.displayText)
			}
		}
		combined := strings.Join(parts, "")
		if committedAny {
			lastEmitted = combined
			if combined != "" {
				sendOut(desktopResult{partial: true, entry: caption{Text: combined}})
			}
			return
		}
		if combined != lastEmitted {
			lastEmitted = combined
			sendOut(desktopResult{partial: true, entry: caption{Text: combined}})
		}
	}

	setFatal := func(err error) {
		mu.Lock()
		if fatalErr == nil {
			fatalErr = err
			cancelPartials()
			cancel()
		}
		mu.Unlock()
	}

	captureStop := make(chan struct{})
	go func() {
		select {
		case <-stop:
		case <-ctx.Done():
		}
		close(captureStop)
	}()

	captureErr := capture(captureStop, func(part capturedAudio) {
		mu.Lock()
		if fatalErr != nil {
			mu.Unlock()
			return
		}
		uid := part.uttID
		seq := part.seq
		if uid <= 0 {
			uid = syntheticUttID
			if part.partial {
				syntheticSeq++
				seq = syntheticSeq
			} else {
				syntheticUttID++
				syntheticSeq = 0
			}
		}
		if uid > maxSeenID {
			maxSeenID = uid
		}
		first, last := voiceRange(part.samples)
		if last == 0 {
			if !part.partial {
				finals[uid] = cloudFinalState{}
				emitLocked()
			}
			mu.Unlock()
			return
		}
		voiced := append([]float32(nil), part.samples[first:last]...)
		rawEnd := rawVoiceEnd(part.samples)
		startTime := part.start + time.Duration(first)*time.Second/sampleRate
		endTime := part.start + time.Duration(last)*time.Second/sampleRate

		if !part.partial {
			// Promote only when the phrase ended on genuine trailing silence and a completed partial
			// already covered the full voiced speech end (within 40ms).
			if part.fromSilence {
				if d, ok := drafts[uid]; ok && d.rawText != "" && d.voicedEnd >= rawEnd-sampleRate/25 {
					finals[uid] = cloudFinalState{entry: caption{Start: startTime, End: endTime, Text: d.rawText}}
					emitLocked()
					mu.Unlock()
					return
				}
			}
			mu.Unlock()

			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case finalSem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-finalSem }()

				reqCtx, reqCancel := context.WithTimeout(ctx, 12*time.Second)
				defer reqCancel()
				text, _, err := cloud.transcribeContext(reqCtx, voiced, 1)
				if err != nil {
					if isFatalCloudErr(err) {
						setFatal(err)
						return
					}
					mu.Lock()
					consecutiveErrs++
					// Fall back to the latest partial draft if a transient network glitch hit the final call.
					fallback := drafts[uid].rawText
					shouldAbort := consecutiveErrs >= 4 && fallback == ""
					if !shouldAbort {
						finals[uid] = cloudFinalState{entry: caption{Start: startTime, End: endTime, Text: fallback}}
						emitLocked()
					}
					mu.Unlock()
					if shouldAbort {
						setFatal(err)
					}
					return
				}
				mu.Lock()
				consecutiveErrs = 0
				finals[uid] = cloudFinalState{entry: caption{Start: startTime, End: endTime, Text: text}}
				emitLocked()
				mu.Unlock()
			}()
			return
		}

		// Partial preview request: skip cleanly if concurrency budget is already saturated.
		mu.Unlock()
		select {
		case partialSem <- struct{}{}:
		default:
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-partialSem }()
			reqCtx, reqCancel := context.WithTimeout(partialCtx, 6*time.Second)
			defer reqCancel()
			text, _, err := cloud.transcribeContext(reqCtx, voiced, 0)
			if err != nil {
				if isFatalCloudErr(err) {
					setFatal(err)
				}
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if fatalErr != nil || uid < nextCommitID {
				return
			}
			if _, alreadyFinal := finals[uid]; alreadyFinal {
				return
			}
			prev, hasPrev := drafts[uid]
			if hasPrev && seq <= prev.seq {
				return
			}
			consecutiveErrs = 0
			display := stabilizeCloudDraft(prev.rawText, text, prev.displayText, profile.UseLCP2)
			drafts[uid] = cloudDraftState{
				seq:         seq,
				voicedEnd:   rawEnd,
				rawText:     text,
				displayText: display,
			}
			emitLocked()
		}()
	})

	// Capture has stopped: cancel stale partials right away, let final tails finish cleanly.
	cancelPartials()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		cancel()
		<-done
	}

	mu.Lock()
	err := fatalErr
	mu.Unlock()
	if err == nil {
		err = captureErr
	}
	sendOut(desktopResult{err: err, finished: true})
}
