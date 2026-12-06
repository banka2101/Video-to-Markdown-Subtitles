package main

import (
	"fmt"
	"strconv"
	"strings"
)

type playbackMenu struct {
	Page     string
	X, Y     int32
	Rotation int
	Fill     bool
	Info     []string
	Error    string
	bounds   rect
}

func (w *window) closePlayerMenu() {
	if w.playerMenu.Page == "" {
		return
	}
	w.playerMenu = playbackMenu{}
	w.web.moveVideo()
	w.web.send()
}

func (w *window) openPlayerMenu(x, y int32) {
	if !w.fullscreen || w.player == nil || w.desktopMode || w.media == "" || w.fastTranscribing() {
		return
	}
	w.playerMenu = playbackMenu{Page: "main", X: x, Y: y, Rotation: int(w.player.number("video-rotate")), Fill: w.player.number("panscan") > 0}
	w.web.send()
}

func (w *window) applyPlayerOption(req webRequest) {
	m, p := &w.playerMenu, w.player
	if !w.fullscreen || m.Page == "" || p == nil {
		return
	}
	m.Error = ""
	var err error
	switch req.Detail {
	case "main", "eq":
		m.Page = req.Detail
	case "properties":
		m.Page = req.Detail
		m.Info = []string{w.media, timestampDuration(w.length), p.property("width") + " × " + p.property("height"), fmt.Sprintf("%.2f fps", p.number("container-fps")), p.property("video-codec"), p.property("audio-codec"), p.property("hwdec-current")}
	case "rotate":
		angle := (m.Rotation + 90) % 360
		err = p.cmd("set", "video-rotate", strconv.Itoa(angle))
		m.Rotation = int(p.number("video-rotate"))
	case "fill":
		value := "1"
		if m.Fill {
			value = "0"
		}
		err = p.cmd("set", "panscan", value)
		m.Fill = p.number("panscan") > 0
	case "gains":
		if m.Page != "eq" {
			return
		}
		var filters []string
		for i, freq := range []int{100, 300, 1000, 3000, 10000} {
			gain := req.Gains[i]
			if gain < -12 || gain > 12 {
				return
			}
			if gain != 0 {
				filters = append(filters, fmt.Sprintf("equalizer=f=%d:width_type=o:width=1:g=%d", freq, gain))
			}
		}
		if len(filters) == 0 {
			err = p.cmd("af", "clr", "")
		} else {
			err = p.cmd("af", "set", "lavfi=["+strings.Join(filters, ",")+"]")
		}
		if err == nil {
			w.gains = req.Gains
		}
	}
	if err != nil {
		m.Error = err.Error()
	}
	w.web.send()
}
