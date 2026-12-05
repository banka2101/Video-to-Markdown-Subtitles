package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPacedDesktopPreview(t *testing.T) {
	media := os.Getenv("KETING_LIVE_TEST_VIDEO")
	if media == "" {
		t.Skip("requires a local speech sample and installed model")
	}
	root, err := filepath.Abs("smoke/automated-v2")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range scanModels(root) {
		if m.ID == "qwen3-asr-gpu" {
			selectedModel.Store(m)
			break
		}
	}
	selectedBackend.Store("gpu")
	r, err := openRecognizer(root)
	if err != nil {
		t.Fatal(err)
	}
	defer shutdownGPU()
	engine := make(chan *recognizer, 1)
	engine <- r
	samples, err := extractAudio(context.Background(), root, media, 0)
	if err != nil {
		t.Fatal(err)
	}
	first, last := voiceRange(samples)
	samples = samples[first:last]
	if len(samples) < 5*sampleRate {
		t.Fatal("requires five seconds of speech")
	}
	start := time.Now()
	replay := func(stop <-chan struct{}, emit func(capturedAudio)) error {
		for n := previewSamples; n < 5*sampleRate; n += previewSamples {
			time.Sleep(time.Until(start.Add(time.Duration(n) * time.Second / sampleRate)))
			emit(capturedAudio{samples: samples[:n], partial: true})
		}
		time.Sleep(time.Until(start.Add(5 * time.Second)))
		emit(capturedAudio{samples: samples[:5*sampleRate]})
		return nil
	}
	out := make(chan desktopResult, 12)
	go runDesktopRecognition(root, engine, make(chan struct{}), out, replay)
	var previews, finals int
	for {
		r := <-out
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.finished {
			break
		}
		if r.partial {
			previews++
			if previews == 1 {
				elapsed := time.Since(start)
				t.Logf("first preview %s: %s", elapsed, r.entry.Text)
				if elapsed >= 5*time.Second {
					t.Error("late first preview")
				}
			}
		} else if r.entry.Text != "" {
			finals++
		}
	}
	if previews < 2 || finals != 1 {
		t.Fatalf("previews %d finals %d", previews, finals)
	}
	t.Logf("%d previews, one final", previews)
}
