package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const sampleRate = 16000
const chunkSeconds = 10

type caption struct {
	Start, End time.Duration
	Text       string
}

func timestamp(t time.Duration, milliseconds bool) string {
	ms := t.Milliseconds()
	result := fmt.Sprintf("%02d:%02d:%02d", ms/3600000, ms/60000%60, ms/1000%60)
	if milliseconds {
		return fmt.Sprintf("%s,%03d", result, ms%1000)
	}
	return result
}

func exportCaptions(root, media string, captions []caption, markdown bool) (string, error) {
	if len(captions) == 0 {
		return "", fmt.Errorf("还没有可导出的字幕")
	}
	name := strings.TrimSuffix(filepath.Base(media), filepath.Ext(media))
	var out strings.Builder
	ext := ".srt"
	if markdown {
		ext = ".md"
		fmt.Fprintf(&out, "# %s\r\n\r\n", mdEscape(name))
	}
	for i, entry := range captions {
		if markdown {
			fmt.Fprintf(&out, "**%s**　%s\r\n\r\n", timestamp(entry.Start, false), mdEscape(entry.Text))
		} else {
			fmt.Fprintf(&out, "%d\r\n%s --> %s\r\n%s\r\n\r\n", i+1, timestamp(entry.Start, true), timestamp(entry.End, true), entry.Text)
		}
	}
	dir := filepath.Join(root, "exports")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	// Exporting again should keep the user's earlier exports.
	name = strings.TrimRight(strings.ToValidUTF8(name, "_"), " .")
	if name == "" {
		name = "字幕"
	}
	for i := 1; ; i++ {
		base := name
		if i > 1 {
			base = fmt.Sprintf("%s (%d)", name, i)
		}
		path := filepath.Join(dir, base+ext)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.WriteString(out.String())
		closeErr := file.Close()
		if writeErr == nil {
			writeErr = closeErr
		}
		if writeErr != nil {
			_ = os.Remove(path)
		}
		return path, writeErr
	}
}

func mdEscape(s string) string {
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "`", "\\`", "[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;").Replace(s)
}

// Keep the original audio timeline while discarding leading and trailing silence.
func voiceRange(samples []float32) (int, int) {
	const frame = sampleRate / 50
	const pad = sampleRate / 8
	first, last := -1, 0
	for start := 0; start < len(samples); start += frame {
		end := min(start+frame, len(samples))
		var energy float32
		for _, value := range samples[start:end] {
			energy += value * value
		}
		if energy/float32(end-start) < 0.000025 {
			continue
		}
		if first < 0 {
			first = start
		}
		last = end
	}
	if first < 0 || last-first < sampleRate/8 {
		return 0, 0
	}
	return max(first-pad, 0), min(last+pad, len(samples))
}
