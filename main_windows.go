package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	defer shutdownGPU()
	invocationDir, _ = os.Getwd()
	executable, err := os.Executable()
	if err != nil {
		messageError(err.Error())
		return
	}
	root := filepath.Dir(executable)
	// Keep SDK-independent model paths ASCII even when the app is under a Chinese path.
	initial := ""
	if len(os.Args) == 2 && len(os.Args[1]) > 0 && os.Args[1][0] != '-' {
		initial, _ = filepath.Abs(os.Args[1])
	}
	media := ""
	if len(os.Args) == 3 {
		media, _ = filepath.Abs(os.Args[2])
	}
	if err = os.Chdir(root); err != nil {
		messageError(err.Error())
		return
	}
	_ = os.Setenv("TMP", root)
	_ = os.Setenv("TEMP", root)
	if len(os.Args) >= 2 && os.Args[1] == "--cli" {
		code := runAgentCLI(root, os.Args[2:])
		shutdownGPU()
		os.Exit(code)
	}
	if len(os.Args) == 2 && os.Args[1] == "--detect-gpu" {
		fmt.Println(gpuReport())
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--check-loopback" {
		stop := make(chan struct{})
		timer := time.AfterFunc(650*time.Millisecond, func() { close(stop) })
		defer timer.Stop()
		if err := captureDesktop(stop, func(capturedAudio) {}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("WASAPI 默认输出环回初始化通过")
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--check-player" {
		p, err := openPlayer(root, 0)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		p.close()
		fmt.Println("mpv 初始化通过")
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--check-player" {
		if err := checkRepeatedMedia(root, media); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--check-runtime" {
		dll, err := loadDLL(filepath.Join(root, "runtime", "sherpa-onnx-c-api.dll"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, symbol := range []string{"SherpaOnnxCreateOfflineRecognizer", "SherpaOnnxAcceptWaveformOffline", "SherpaOnnxGetOfflineStreamResultAsJson"} {
			if _, err := dll.FindProc(symbol); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		_ = dll.Release()
		fmt.Println("Sherpa Windows 原生库及识别入口通过")
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--transcribe" {
		if err := runTranscribe(root, media); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--benchmark" {
		bootstrap := &window{root: root}
		bootstrap.initModels()
		loadStart := time.Now()
		r, err := openRecognizer(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer r.close()
		fmt.Println(engineDescription())
		fmt.Printf("model initialization=%.3fs device=%s\n", time.Since(loadStart).Seconds(), deviceDescription())
		for _, offset := range []int{0, 10, 20, 30} {
			samples, err := extractAudio(context.Background(), root, media, offset)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			start := time.Now()
			text, err := r.transcribe(samples)
			fmt.Printf("offset=%ds audio=%.2fs inference=%.3fs text=%s error=%v\n", offset, float64(len(samples))/sampleRate, time.Since(start).Seconds(), text, err)
			if err != nil {
				os.Exit(1)
			}
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--transcribe-loopback" {
		seconds, err := strconv.Atoi(os.Args[2])
		if err != nil || seconds < 1 || seconds > 120 {
			fmt.Fprintln(os.Stderr, "指定 1–120 秒")
			os.Exit(1)
		}
		if err := runLoopbackCheck(root, time.Duration(seconds)*time.Second); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	checkWeb := len(os.Args) >= 2 && os.Args[1] == "--check-webview"
	if checkWeb && media != "" {
		initial = media
	}
	if err := runWindow(root, initial, checkWeb); err != nil {
		if checkWeb {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		messageError(err.Error())
	}
}

func runLoopbackCheck(root string, duration time.Duration) error {
	stop := make(chan struct{})
	timer := time.AfterFunc(duration, func() { close(stop) })
	defer timer.Stop()
	out := make(chan desktopResult)
	go transcribeDesktop(root, make(chan *recognizer, 1), stop, out)
	var captions []caption
	for {
		result := <-out
		if result.err != nil {
			return result.err
		}
		if result.finished {
			break
		}
		if result.partial {
			continue
		}
		if result.entry.Text != "" {
			captions = append(captions, result.entry)
			fmt.Println(timestamp(result.entry.Start, false), result.entry.Text)
		}
	}
	path, err := exportCaptions(root, "系统声音测试.wav", captions, true)
	if err == nil {
		fmt.Println(path)
	}
	return err
}

func runTranscribe(root, media string) error {
	media, err := localMedia(media)
	if err != nil {
		return err
	}
	r, err := openRecognizer(root)
	if err != nil {
		return err
	}
	defer r.close()
	ctx := context.Background()
	start := time.Now()
	var captions []caption
	if r.cloud != nil {
		captions, _, err = transcribeCloudFile(ctx, root, r, media, 0, 6)
		if err != nil {
			return err
		}
		for _, entry := range captions {
			fmt.Println(timestamp(entry.Start, false), entry.Text)
		}
	} else {
		for offset := 0; ; offset += chunkSeconds {
			entry, eof, err := chunkCaption(ctx, r, root, media, offset)
			if err != nil {
				return err
			}
			if eof {
				break
			}
			if entry.Text != "" {
				captions = append(captions, entry)
				fmt.Println(timestamp(entry.Start, false), entry.Text)
			}
		}
	}
	for _, markdown := range []bool{true, false} {
		path, err := exportCaptions(root, media, captions, markdown)
		if err != nil {
			return err
		}
		fmt.Println(path)
	}
	fmt.Println("耗时", time.Since(start).Round(time.Millisecond))
	return nil
}
