package main

import (
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

//go:embed hotwords/*.txt
var defaultHotwords embed.FS

type hotwordProfile struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
	Error   string `json:"error"`
}

func initHotwords(root string) error {
	dir := filepath.Join(root, "hotwords")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	marker := filepath.Join(dir, ".initialized")
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	files, _ := defaultHotwords.ReadDir("hotwords")
	for _, f := range files {
		path := filepath.Join(dir, f.Name())
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			continue
		}
		data, _ := defaultHotwords.ReadFile("hotwords/" + f.Name())
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		_, err = file.Write(data)
		closed := file.Close()
		if err != nil {
			return err
		}
		if closed != nil {
			return closed
		}
	}
	return os.WriteFile(marker, []byte("1"), 0644)
}

func hotwordPath(root, id string) (string, error) {
	if id == "" || filepath.Base(id) != id || !strings.HasSuffix(id, ".txt") || strings.ContainsAny(id, ":\\/<>|?*\n\r") || strings.HasPrefix(id, ".") {
		return "", fmt.Errorf("请输入有效的 TXT 词表名称")
	}
	path := filepath.Join(root, "hotwords", id)
	if stat, err := os.Lstat(path); err == nil && !stat.Mode().IsRegular() {
		return "", fmt.Errorf("词表必须是普通 TXT 文件")
	}
	return path, nil
}

func parseHotwords(text string) ([]string, error) {
	if len(text) > 65536 || !utf8.ValidString(text) {
		return nil, fmt.Errorf("词表须为 UTF-8，大小最多 64 KB")
	}
	var terms []string
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		term := strings.TrimSpace(line)
		if term == "" || strings.HasPrefix(term, "#") || seen[term] {
			continue
		}
		if len([]rune(term)) > 64 {
			return nil, fmt.Errorf("每个热词最多 64 个字符")
		}
		terms = append(terms, term)
		seen[term] = true
	}
	return terms, nil
}

func readHotwordFile(root, id string) (string, error) {
	path, err := hotwordPath(root, id)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil {
		return "", err
	}
	_, err = parseHotwords(string(data))
	return string(data), err
}

func hotwordProfiles(root string, p preferences) []hotwordProfile {
	files, _ := os.ReadDir(filepath.Join(root, "hotwords"))
	result := []hotwordProfile{}
	enabled := "\n" + p.Hotwords + "\n"
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".txt") {
			continue
		}
		item := hotwordProfile{ID: f.Name(), Name: strings.TrimSuffix(f.Name(), ".txt"), Enabled: strings.Contains(enabled, "\n"+f.Name()+"\n")}
		text, err := readHotwordFile(root, f.Name())
		item.Text = text
		if err != nil {
			item.Error = err.Error()
		}
		result = append(result, item)
	}
	return result
}

func hotwordPrompt(root string, p preferences) (string, error) {
	var terms []string
	seen := map[string]bool{}
	for _, id := range strings.Split(p.Hotwords, "\n") {
		if id == "" {
			continue
		}
		text, err := readHotwordFile(root, id)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		items, err := parseHotwords(text)
		if err != nil {
			return "", err
		}
		for _, term := range items {
			if !seen[term] {
				seen[term] = true
				terms = append(terms, term)
			}
		}
	}
	if len(terms) == 0 {
		return "", nil
	}
	joined := strings.Join(terms, "、")
	if len(terms) > 128 || len([]rune(joined)) > 1600 {
		return "", fmt.Errorf("已启用热词合计最多 128 个、1600 字符，请减少勾选或缩短词表")
	}
	return "参考词汇：" + joined, nil
}
