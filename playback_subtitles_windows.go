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
	path := filepath.Join(dir, "current.ass")
	var out strings.Builder
	width, height, size := w.videoMetrics()
	align, margin := 2, 16
	if w.fullscreen {
		margin = 72
	}
	if w.settings.VideoTop {
		align, margin = 8, 16
	}
	fmt.Fprintf(&out, `[Script Info]
ScriptType: v4.00+
PlayResX: %d
PlayResY: %d
WrapStyle: 2
ScaledBorderAndShadow: yes
[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Microsoft YaHei UI,%d,&H00FFFFFF,&H00FFFFFF,&H00120D18,&H80000000,-1,0,0,0,100,100,0,0,1,2,1,%d,12,12,%d,1
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`, width, height, size, align, margin)
	escape := strings.NewReplacer("\\", "＼", "{", "｛", "}", "｝", "\n", `\N`)
	for _, entry := range w.captions() {
		for _, cue := range w.videoCues(entry) {
			fmt.Fprintf(&out, "Dialogue: 0,%s,%s,Default,,0,0,0,,{\\fad(105,85)\\fscx97\\fscy97\\t(0,115,\\fscx100\\fscy100)}%s\n", assTime(cue.Start), assTime(cue.End), escape.Replace(cue.Text))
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

func assTime(t time.Duration) string {
	cs := t.Milliseconds() / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

func (w *window) videoMetrics() (int, int, int) {
	b := w.webVideo
	dpi := max(1, w.dpi)
	width, height := int((b.right-b.left)*96/dpi), int((b.bottom-b.top)*96/dpi)
	size := w.settings.VideoSize
	if !w.fullscreen {
		size = max(12, size*3/4)
	}
	return max(160, width), max(100, height), size
}

// Page long segments at the current display width without changing exported text.
func (w *window) videoCues(c caption) []caption {
	width, _, size := w.videoMetrics()
	limit := max(2, (width-56)/(size+1))
	text := []rune(strings.Join(strings.Fields(c.Text), " "))
	var cues []caption
	if len(text) == 0 {
		return nil
	}
	pages := (len(text) + 2*limit - 1) / (2 * limit)
	for i := 0; i < pages; i++ {
		part := text[i*len(text)/pages : (i+1)*len(text)/pages]
		line := string(part)
		if len(part) > limit {
			mid := (len(part) + 1) / 2
			line = string(part[:mid]) + "\n" + string(part[mid:])
		}
		span := c.End - c.Start
		cues = append(cues, caption{Start: c.Start + span*time.Duration(i)/time.Duration(pages), End: c.Start + span*time.Duration(i+1)/time.Duration(pages), Text: line})
	}
	return cues
}
