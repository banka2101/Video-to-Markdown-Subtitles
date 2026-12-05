package main

import (
	"strings"
	"testing"
	"time"
)

func TestAgentArgumentsAcceptOptionsAfterPaths(t *testing.T) {
	req, err := parseAgentArgs([]string{"transcribe", `E:\中文视频\第一课.mp4`, "--model", "0.6B", "--backend=gpu", "--format", "md"})
	if err != nil || len(req.Args) != 1 || req.Options["model"] != "0.6B" || req.Options["backend"] != "gpu" || !strings.Contains(req.Args[0], "第一课") {
		t.Fatalf("CLI arguments: %+v, %v", req, err)
	}
	for _, args := range [][]string{{"status", "--unknown", "x"}, {"status", "--instance"}} {
		if _, err := parseAgentArgs(args); err == nil {
			t.Fatalf("invalid args accepted: %v", args)
		}
	}
}

func TestAgentNamedPipeRoundTripWithoutAWindow(t *testing.T) {
	w := &window{root: t.TempDir(), settings: preferences{FontSize: 28, SubtitleLayout: "overlay", Backend: "auto"}}
	stop := w.startAgentServer()
	defer stop()
	if w.agentRequests == nil {
		t.Fatal("private named pipe could not be registered")
	}
	pumpStop := make(chan struct{})
	defer close(pumpStop)
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case call := <-w.agentRequests:
				call.reply <- w.applyAgent(call.request)
			case <-ticker.C:
				w.tickAgentFiles()
			case <-pumpStop:
				return
			}
		}
	}()
	response, err := sendAgentRequest(w.root, agentRequest{Command: "status", Options: map[string]string{}})
	if err != nil || !response.OK {
		t.Fatalf("named pipe status: %+v, %v", response, err)
	}
}

func TestAgentMutationsValidateBeforeChangingState(t *testing.T) {
	w := &window{root: t.TempDir(), settings: preferences{FontSize: 28, SubtitleLayout: "overlay", Backend: "auto"}}
	for _, req := range []agentRequest{{Command: "seek", Args: []string{"NaN"}}, {Command: "overlay", Args: []string{"font", "999"}}, {Command: "layout", Args: []string{"invalid"}}, {Command: "fullscreen", Args: []string{"enter"}}, {Command: "model", Args: []string{"unknown"}, Options: map[string]string{"backend": "invalid"}}} {
		response := w.applyAgent(req)
		if response.OK || response.Code == "" {
			t.Fatalf("invalid operation accepted: %+v => %+v", req, response)
		}
	}
	if w.settings.FontSize != 28 || w.settings.SubtitleLayout != "overlay" || w.media != "" {
		t.Fatal("invalid operations changed application state")
	}
}
