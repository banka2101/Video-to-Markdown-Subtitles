package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHotwordProfilesAndContext(t *testing.T) {
	root := t.TempDir()
	if err := initHotwords(root); err != nil {
		t.Fatal(err)
	}
	if len(hotwordProfiles(root, preferences{})) != 3 {
		t.Fatal("missing default vocabularies")
	}
	path := filepath.Join(root, "hotwords", "微积分.txt")
	text := "\ufeff极限\r\n导数\r\n导数\r\n# comment\r\n"
	os.WriteFile(path, []byte(text), 0644)
	if err := initHotwords(root); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != text {
		t.Fatal("overwrote user vocabulary")
	}
	p := preferences{Hotwords: "微积分.txt\n线性代数.txt"}
	prompt, err := hotwordPrompt(root, p)
	if err != nil || strings.Count(prompt, "导数") != 1 || !strings.Contains(prompt, "特征值") {
		t.Fatal(prompt, err)
	}
	if _, err := hotwordPath(root, "../outside.txt"); err == nil {
		t.Fatal("path traversal allowed")
	}
	if _, err := parseHotwords(string([]byte{255})); err == nil {
		t.Fatal("invalid UTF8 allowed")
	}
	os.Remove(path)
	if _, err := hotwordPrompt(root, p); err != nil {
		t.Fatal(err)
	}
	w := window{root: root, settings: p}
	w.editHotwords(webRequest{Action: "enableHotwords", Profile: "线性代数.txt", Enabled: false})
	if strings.Contains(w.settings.Hotwords, "线性代数") {
		t.Fatal("disable failed")
	}
	os.WriteFile(filepath.Join(root, "hotwords", "oversized.txt"), []byte(strings.Repeat("词\n", 129)), 0644)
	// Use unique terms to exercise the combined prompt budget.
	var terms []string
	for i := 0; i < 129; i++ {
		terms = append(terms, strings.Repeat("甲", i/64)+string(rune(0x4e10+i)))
	}
	os.WriteFile(filepath.Join(root, "hotwords", "oversized.txt"), []byte(strings.Join(terms, "\n")), 0644)
	w.editHotwords(webRequest{Action: "enableHotwords", Profile: "oversized.txt", Enabled: true})
	if strings.Contains(w.settings.Hotwords, "oversized") {
		t.Fatal("oversized prompt enabled")
	}
}

func TestQwenHotwordsReachSystemPrompt(t *testing.T) {
	root := t.TempDir()
	initHotwords(root)
	savePreferences(root, preferences{Hotwords: "微积分.txt"})
	seen := false
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		var body struct {
			Messages []struct {
				Role    string
				Content any
			}
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		prompt, ok := body.Messages[0].Content.(string)
		if !ok || body.Messages[0].Role != "system" || !strings.Contains(prompt, "洛必达") {
			t.Fatal("missing model context", body)
		}
		seen = true
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"choices\":[{\"message\":{\"content\":\"导数\"}}]}"))}, nil
	})}
	r := gpuRuntime{root: root, family: "qwen3-asr", url: "http://localhost", client: client}
	text, err := r.request([]byte("test-audio"))
	if err != nil || text != "导数" || !seen {
		t.Fatal(text, err)
	}
}

func TestDeleteEnabledVocabularyStaysDeleted(t *testing.T) {
	root := t.TempDir()
	if err := initHotwords(root); err != nil {
		t.Fatal(err)
	}
	w := window{root: root, settings: preferences{Hotwords: "微积分.txt\n线性代数.txt"}}
	w.deleteHotwords("微积分.txt")
	if _, err := os.Stat(filepath.Join(root, "hotwords", "微积分.txt")); !os.IsNotExist(err) {
		t.Fatal("vocabulary retained", err)
	}
	if strings.Contains(loadPreferences(root).Hotwords, "微积分") {
		t.Fatal("enabled profile retained")
	}
	if err := initHotwords(root); err != nil {
		t.Fatal(err)
	}
	if len(hotwordProfiles(root, w.settings)) != 2 {
		t.Fatal("deleted default restored")
	}
}
