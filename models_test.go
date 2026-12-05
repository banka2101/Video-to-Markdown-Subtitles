package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestModelCatalogIgnoresIncompleteAndAmbiguousFolders(t *testing.T) {
	root := t.TempDir()
	write := func(folder, name string) {
		t.Helper()
		path := filepath.Join(root, "models", folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("GGUF model fixture"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("complete", "Qwen3-ASR-Q8.gguf")
	write("complete", "mmproj-BF16.gguf")
	write("partial", "model.gguf.part")
	write("partial", "mmproj.gguf")
	write("ambiguous", "one.gguf")
	write("ambiguous", "two.gguf")
	write("ambiguous", "mmproj.gguf")
	write("missing-projector", "model.gguf")
	catalog := scanModels(root)
	if len(catalog) != 1 || catalog[0].ID != "complete" || catalog[0].Engine != "gguf" {
		t.Fatalf("unsafe or ambiguous models exposed: %+v", catalog)
	}
}

func TestWhisperRequiresPairedDecoderAndTokens(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "models", "whisper-tiny")
	os.MkdirAll(folder, 0755)
	os.WriteFile(filepath.Join(folder, "tiny-encoder.int8.onnx"), []byte("fixture"), 0644)
	if len(scanModels(root)) != 0 {
		t.Fatal("encoder-only model was selectable")
	}
	os.WriteFile(filepath.Join(folder, "tiny-decoder.int8.onnx"), []byte("fixture"), 0644)
	os.WriteFile(filepath.Join(folder, "tiny-tokens.txt"), []byte("fixture"), 0644)
	catalog := scanModels(root)
	if len(catalog) != 1 || catalog[0].Engine != "whisper" || catalog[0].Encoder != "tiny-encoder.int8.onnx" {
		t.Fatalf("Whisper pair not recognized: %+v", catalog)
	}
}

func TestPortablePreferencesValidateAndPersist(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(`{"model":"custom","backend":"invalid","subtitleFontSize":999,"subtitleLayout":"invalid"}`), 0644); err != nil {
		t.Fatal(err)
	}
	p := loadPreferences(root)
	if p.FontSize != 56 || p.Backend != "auto" || p.SubtitleLayout != "overlay" {
		t.Fatalf("invalid settings were not constrained: %+v", p)
	}
	p.Backend = "gpu"
	p.SubtitleLayout = "separate"
	p.FontSize = 32
	if err := savePreferences(root, p); err != nil {
		t.Fatal(err)
	}
	got := loadPreferences(root)
	if got != p {
		t.Fatalf("preferences round trip: %+v != %+v", got, p)
	}
	if _, err := os.Stat(filepath.Join(root, "settings.json.new")); !os.IsNotExist(err) {
		t.Fatalf("temporary preferences file retained: %v", err)
	}
}

func TestOverlayHitRegionsKeepControlsClickableAndEdgesResizable(t *testing.T) {
	for _, test := range []struct {
		x, y int32
		hit  uintptr
	}{{1, 1, 13}, {699, 1, 14}, {1, 139, 16}, {699, 139, 17}, {350, 2, 12}, {350, 138, 15}, {2, 70, 10}, {698, 70, 11}, {670, 22, 1}, {350, 70, 2}} {
		if got := overlayHit(test.x, test.y, 700, 140, 8, 44, 136); got != test.hit {
			t.Errorf("hit (%d,%d): %d != %d", test.x, test.y, got, test.hit)
		}
	}
}

func TestUninstallAndExternalRemovalRefreshCatalog(t *testing.T) {
	root := t.TempDir()
	w := window{root: root, modelDialog: true}
	for _, id := range []string{"alpha", "beta"} {
		dir := filepath.Join(root, "models", id)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"model.gguf", "mmproj.gguf", "notes.md"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("fixture"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.tickModel()
	if len(w.catalog) != 2 {
		t.Fatal(w.catalog)
	}
	w.uninstallModel("alpha")
	if len(w.catalog) != 1 || w.catalog[0].ID != "beta" {
		t.Fatal(w.status, w.catalog)
	}
	if _, err := os.Stat(filepath.Join(root, "models", "alpha", "notes.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "models", "beta", "mmproj.gguf")); err != nil {
		t.Fatal(err)
	}
	w.lastModelScan = time.Time{}
	w.tickModel()
	if len(w.catalog) != 0 {
		t.Fatal(w.catalog)
	}
}
