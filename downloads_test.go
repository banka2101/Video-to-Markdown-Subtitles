package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestBackgroundDownloadResumesVerifiesAndInstalls(t *testing.T) {
	root := t.TempDir()
	offer, _ := findOffer("qwen06")
	previous := downloadSnapshot()
	defer updateDownload(func(s *downloadState) { *s = previous })
	original := downloadHTTP
	defer func() { downloadHTTP = original }()
	payload := "a verified model fixture"
	sum := sha256.Sum256([]byte(payload))
	hash := hex.EncodeToString(sum[:])
	names := []string{"Qwen3-ASR-0.6B-Q8_0.gguf", "mmproj-Qwen3-ASR-0.6B-BF16.gguf"}
	stage := filepath.Join(root, "models", ".downloads", offer.ID)
	os.MkdirAll(stage, 0755)
	os.WriteFile(filepath.Join(stage, names[0])+".part", []byte(payload[:5]), 0644)
	resumed := false
	downloadHTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		body := payload
		status := 200
		headers := http.Header{}
		if strings.HasSuffix(req.URL.Path, "/repo/files") {
			files := []map[string]any{}
			for _, name := range names {
				files = append(files, map[string]any{"Path": name, "Type": "blob", "Sha256": hash, "Size": len(payload)})
			}
			raw, _ := json.Marshal(map[string]any{"Code": 200, "Data": map[string]any{"Files": files}})
			body = string(raw)
		} else if req.Header.Get("Range") == "bytes=5-" {
			resumed = true
			body = payload[5:]
			status = 206
			headers.Set("Content-Range", fmt.Sprintf("bytes 5-%d/%d", len(payload)-1, len(payload)))
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if err := fetchModel(context.Background(), root, offer); err != nil {
		t.Fatal(err)
	}
	if !resumed {
		t.Fatal("resume was not requested")
	}
	for _, name := range names {
		if !checkModelFile(filepath.Join(root, "models", offer.Folder, name), modelFile{name, hash, int64(len(payload))}) {
			t.Fatal("installed unverified model")
		}
	}
	for _, bad := range []string{"../outside", "/outside", "C:/outside", "x\\..\\outside"} {
		if _, err := safeDownloadPath(stage, bad); err == nil {
			t.Fatalf("unsafe path accepted: %s", bad)
		}
	}
}
