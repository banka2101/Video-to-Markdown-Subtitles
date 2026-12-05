package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExportSubtitleFiles(t *testing.T) {
	root := t.TempDir()
	captions := []caption{{Start: time.Hour + 4150*time.Millisecond, End: time.Hour + 5*time.Second, Text: "考研数学：[例 1]"}}
	md, err := exportCaptions(root, "高数.mp4", captions, true)
	if err != nil {
		t.Fatal(err)
	}
	srt, err := exportCaptions(root, "高数.mp4", captions, false)
	if err != nil {
		t.Fatal(err)
	}
	next, err := exportCaptions(root, "高数.mp4", captions, true)
	if err != nil || next == md {
		t.Fatalf("repeat export reused an existing file: %s, %v", next, err)
	}
	for path, want := range map[string]string{
		md:  "**01:00:04**　考研数学：\\[例 1\\]",
		srt: "01:00:04,150 --> 01:00:05,000\r\n考研数学：[例 1]",
	} {
		content, err := os.ReadFile(path)
		if err != nil || filepath.Dir(path) != filepath.Join(root, "exports") || !strings.Contains(string(content), want) {
			t.Fatalf("%s: %q, %v", path, content, err)
		}
	}
}

func TestVoiceRangeKeepsSourceTiming(t *testing.T) {
	samples := make([]float32, sampleRate*2)
	if a, b := voiceRange(samples); a != 0 || b != 0 {
		t.Fatalf("silence range: %d..%d", a, b)
	}
	for i := sampleRate; i < sampleRate*3/2; i++ {
		samples[i] = 0.1
	}
	if a, b := voiceRange(samples); a >= sampleRate || a <= 0 || b <= sampleRate*3/2 || b >= len(samples) {
		t.Fatalf("speech range: %d..%d", a, b)
	}
}

func TestCompletedFolderQueueDoesNotAdvanceAgain(t *testing.T) {
	w := &window{queueExported: true, queueFast: true, player: &player{}, status: "任务完成"}
	w.advanceQueue()
	if w.queueIndex != 0 || w.status != "任务完成" {
		t.Fatal("completed queue was advanced again")
	}
}
