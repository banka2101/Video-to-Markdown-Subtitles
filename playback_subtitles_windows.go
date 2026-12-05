package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (w *window) updatePlaybackSubtitles() error {
	if w.player == nil {
		return nil
	}
	dir := filepath.Join(w.root, ".runtime", fmt.Sprintf("session-%d", os.Getpid()), "subtitles")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "current.srt")
	var out strings.Builder
	index := 0
	for _, entry := range w.captions() {
		text := []rune(entry.Text)
		for start := 0; start < len(text); start += 26 {
			end := min(start+26, len(text))
			from := entry.Start + (entry.End-entry.Start)*time.Duration(start)/time.Duration(len(text))
			to := entry.Start + (entry.End-entry.Start)*time.Duration(end)/time.Duration(len(text))
			index++
			fmt.Fprintf(&out, "%d\n%s --> %s\n%s\n\n", index, timestamp(from, true), timestamp(to, true), string(text[start:end]))
		}
	}
	temp := path + ".new"
	if err := os.WriteFile(temp, []byte(out.String()), 0644); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	_ = w.player.cmd("sub-remove")
	return w.player.cmd("sub-add", path, "select")
}
