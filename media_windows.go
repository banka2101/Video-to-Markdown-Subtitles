package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

func cstr(s string) *byte {
	p, _ := syscall.BytePtrFromString(s)
	return p
}

func cstring(p uintptr) string {
	if p == 0 {
		return ""
	}
	bytes := make([]byte, 0, 256)
	for i := uintptr(0); i < 65536; i++ {
		b := *(*byte)(unsafe.Pointer(p + i))
		if b == 0 {
			break
		}
		bytes = append(bytes, b)
	}
	return string(bytes)
}

// Load a shipped DLL and resolve its private dependencies beside that DLL.
func loadDLL(path string) (*syscall.DLL, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")
	handle, _, err := proc.Call(uintptr(unsafe.Pointer(name)), 0, 0x100|0x800)
	runtime.KeepAlive(name)
	if handle == 0 {
		return nil, fmt.Errorf("加载 %s：%w", filepath.Base(path), err)
	}
	return &syscall.DLL{Name: path, Handle: syscall.Handle(handle)}, nil
}

type player struct {
	lib              *syscall.DLL
	handle           uintptr
	command, getProp *syscall.Proc
	free, destroy    *syscall.Proc
	waitEvent        *syscall.Proc
}

func openPlayer(root string, hwnd uintptr) (*player, error) {
	if err := os.MkdirAll(filepath.Join(root, ".runtime"), 0755); err != nil {
		return nil, err
	}
	lib, err := loadDLL(filepath.Join(root, "runtime", "libmpv-2.dll"))
	if err != nil {
		return nil, err
	}
	p := &player{
		lib: lib, command: lib.MustFindProc("mpv_command"),
		getProp: lib.MustFindProc("mpv_get_property_string"),
		free:    lib.MustFindProc("mpv_free"), destroy: lib.MustFindProc("mpv_terminate_destroy"),
		waitEvent: lib.MustFindProc("mpv_wait_event"),
	}
	p.handle, _, _ = lib.MustFindProc("mpv_create").Call()
	if p.handle == 0 {
		p.close()
		return nil, fmt.Errorf("无法创建播放器")
	}
	set := lib.MustFindProc("mpv_set_option_string")
	options := [][2]string{
		{"log-file", filepath.Join(root, ".runtime", fmt.Sprintf("mpv-%d.log", os.Getpid()))},
		{"config", "no"}, {"load-scripts", "no"}, {"ytdl", "no"},
		{"autoload-files", "no"}, {"save-position-on-quit", "no"},
		{"gpu-shader-cache", "no"}, {"icc-cache", "no"}, {"cache-on-disk", "no"},
		{"idle", "yes"}, {"keep-open", "yes"}, {"osc", "no"},
		{"demuxer-lavf-o", "protocol_whitelist=file"},
		{"vo", "gpu"}, {"gpu-api", "d3d11"}, {"hwdec", "auto-safe"},
		{"sub-font-size", "28"}, {"sub-border-size", "2"}, {"sub-margin-y", "32"},
		{"sub-use-margins", "no"}, {"input-default-bindings", "no"}, {"input-vo-keyboard", "no"},
	}
	if hwnd != 0 {
		options = append(options, [2]string{"wid", strconv.FormatUint(uint64(uint32(hwnd)), 10)})
	} else {
		options = append(options, [2]string{"vo", "null"}, [2]string{"ao", "null"})
	}
	for _, option := range options {
		key, value := cstr(option[0]), cstr(option[1])
		result, _, _ := set.Call(p.handle, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)))
		runtime.KeepAlive(key)
		runtime.KeepAlive(value)
		if int32(result) < 0 {
			p.close()
			return nil, fmt.Errorf("mpv 设置 %s 失败（%d）", option[0], int32(result))
		}
	}
	result, _, _ := lib.MustFindProc("mpv_initialize").Call(p.handle)
	if int32(result) < 0 {
		p.close()
		return nil, fmt.Errorf("mpv 初始化失败（%d）", int32(result))
	}
	return p, nil
}

func (p *player) close() {
	if p.handle != 0 {
		p.destroy.Call(p.handle)
	}
	_ = p.lib.Release()
}

func (p *player) cmd(args ...string) error {
	argv := make([]*byte, len(args)+1)
	for i, arg := range args {
		argv[i] = cstr(arg)
	}
	result, _, _ := p.command.Call(p.handle, uintptr(unsafe.Pointer(&argv[0])))
	runtime.KeepAlive(argv)
	if int32(result) < 0 {
		return fmt.Errorf("mpv %s 失败（%d）", args[0], int32(result))
	}
	return nil
}

func (p *player) property(key string) string {
	name := cstr(key)
	value, _, _ := p.getProp.Call(p.handle, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	if value == 0 {
		return ""
	}
	defer p.free.Call(value)
	return cstring(value)
}

func (p *player) number(key string) float64 {
	value, _ := strconv.ParseFloat(p.property(key), 64)
	return value
}

func portableEnvironment(root string) []string {
	var env []string
	for _, pair := range os.Environ() {
		key, _, _ := bytes.Cut([]byte(pair), []byte{'='})
		if bytes.EqualFold(key, []byte("TEMP")) || bytes.EqualFold(key, []byte("TMP")) {
			continue
		}
		env = append(env, pair)
	}
	return append(env, "TEMP="+root, "TMP="+root)
}

func extractAudio(ctx context.Context, root, media string, offset int) ([]float32, error) {
	var output, diagnostics bytes.Buffer
	args := []string{"-nostdin", "-hide_banner", "-v", "error",
		"-protocol_whitelist", "file,pipe", "-ss", strconv.Itoa(offset), "-i", media,
		"-t", strconv.Itoa(chunkSeconds), "-map", "0:a:0", "-vn", "-sn", "-dn",
		"-ac", "1", "-ar", "16000", "-f", "s16le", "pipe:1"}
	cmd := exec.CommandContext(ctx, filepath.Join(root, "runtime", "ffmpeg.exe"), args...)
	cmd.Env = portableEnvironment(root)
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdout, cmd.Stderr = &output, &diagnostics
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("读取音轨失败：%w %s", err, diagnostics.String())
	}
	raw := output.Bytes()
	samples := make([]float32, len(raw)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
	}
	return samples, nil
}
