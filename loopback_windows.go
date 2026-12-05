package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const previewSamples = sampleRate * 32 / 100

const desktopChunk = 5 * time.Second

type capturedAudio struct {
	partial bool
	start   time.Duration
	samples []float32
}

func checkAudio(hr uintptr, step string) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s失败（0x%08X）", step, uint32(hr))
	}
	return nil
}

// Read the default speaker/headphone endpoint in WASAPI shared loopback mode.
func captureDesktop(stop <-chan struct{}, send func(capturedAudio)) error {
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
	var lastPacket time.Time
	flush := func() {
		if len(samples) > 0 {
			send(capturedAudio{start: start, samples: samples})
			samples = nil
			previewAt = 0
		}
	}
	windowStarted := origin
	for {
		select {
		case <-stop:
			flush()
			return nil
		case tick := <-ticker.C:
			quiet := false
			if len(samples) >= sampleRate/2 {
				_, end := voiceRange(samples[len(samples)-sampleRate/2:])
				quiet = end == 0
			}
			if tick.Sub(windowStarted) >= desktopChunk || (len(samples) >= sampleRate/2 && (quiet || tick.Sub(lastPacket) > 350*time.Millisecond)) {
				flush()
				windowStarted = tick
			} else if len(samples)-previewAt >= previewSamples {
				previewAt = len(samples)
				if _, end := voiceRange(samples); end != 0 {
					send(capturedAudio{start: start, samples: append([]float32(nil), samples...), partial: true})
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
			}
			if status&1 != 0 && len(samples) > 0 {
				flush()
				start = max(time.Since(origin)-time.Duration(frames)*time.Second/sampleRate, 0)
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
	runDesktopRecognition(root, reusable, stop, out, captureDesktop)
}

func runDesktopRecognition(root string, reusable chan *recognizer, stop <-chan struct{}, out chan<- desktopResult, capture func(<-chan struct{}, func(capturedAudio)) error) {
	audio := make(chan capturedAudio, 1)
	previews := make(chan capturedAudio, 1)
	captureErr := make(chan error, 1)
	var r *recognizer
	var err error
	select {
	case r = <-reusable:
	default:
		r, err = openRecognizer(root)
	}
	if err != nil {
		out <- desktopResult{err: err, finished: true}
		return
	}
	defer func() { reusable <- r }()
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
			out <- desktopResult{err: err, finished: true}
			return
		}
		if text != "" || !part.partial {
			out <- desktopResult{partial: part.partial, entry: caption{
				Start: part.start + time.Duration(first)*time.Second/sampleRate,
				End:   part.start + time.Duration(last)*time.Second/sampleRate,
				Text:  text,
			}}
		}
	}
	out <- desktopResult{err: <-captureErr, finished: true}
}
