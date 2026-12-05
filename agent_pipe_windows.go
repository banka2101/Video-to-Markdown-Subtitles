package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type agentInstance struct {
	PID        int    `json:"pid"`
	Pipe       string `json:"pipe"`
	Started    string `json:"started"`
	Executable string `json:"executable"`
	Token      string `json:"token"`
}
type agentCall struct {
	request agentRequest
	reply   chan agentResponse
}

func currentUserSID() (string, error) {
	var token uintptr
	if win(securityDLL, "OpenProcessToken", win(kernel, "GetCurrentProcess"), 8, uintptr(unsafe.Pointer(&token))) == 0 {
		return "", fmt.Errorf("无法读取当前用户令牌")
	}
	defer win(kernel, "CloseHandle", token)
	var size uint32
	win(securityDLL, "GetTokenInformation", token, 1, 0, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return "", fmt.Errorf("无法读取用户 SID")
	}
	buffer := make([]byte, size)
	if win(securityDLL, "GetTokenInformation", token, 1, uintptr(unsafe.Pointer(&buffer[0])), uintptr(size), uintptr(unsafe.Pointer(&size))) == 0 {
		return "", fmt.Errorf("无法读取用户 SID")
	}
	sid := *(*uintptr)(unsafe.Pointer(&buffer[0]))
	var text uintptr
	converted := win(securityDLL, "ConvertSidToStringSidW", sid, uintptr(unsafe.Pointer(&text)))
	runtime.KeepAlive(buffer)
	if converted == 0 {
		return "", fmt.Errorf("无法转换用户 SID")
	}
	defer win(kernel, "LocalFree", text)
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(text)), 256)), nil
}

func processAlive(pid int) bool {
	handle := win(kernel, "OpenProcess", 0x00100000, 0, uintptr(pid))
	if handle == 0 {
		return false
	}
	defer win(kernel, "CloseHandle", handle)
	return win(kernel, "WaitForSingleObject", handle, 0) == 258
}

func agentInstances(root string) []agentInstance {
	paths, _ := filepath.Glob(filepath.Join(root, ".runtime", "agents", "*.json"))
	instances := make([]agentInstance, 0)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var instance agentInstance
		fresh := false
		if json.Unmarshal(raw, &instance) == nil {
			if info, err := os.Stat(agentSnapshotPath(root, instance.PID)); err == nil {
				fresh = time.Since(info.ModTime()) < 8*time.Second
			}
		}
		if instance.PID > 0 && (fresh || processAlive(instance.PID)) && strings.HasPrefix(instance.Pipe, `\\.\pipe\Keting-`) {
			instances = append(instances, instance)
		}
	}
	sort.Slice(instances, func(i, j int) bool { return instances[i].Started > instances[j].Started })
	return instances
}

func sendAgentRequest(root string, req agentRequest) (agentResponse, error) {
	instances := agentInstances(root)
	chosen := -1
	if value := req.Options["instance"]; value != "" {
		pid, err := strconv.Atoi(value)
		if err != nil {
			return agentResponse{}, fmt.Errorf("instance 必须是 PID")
		}
		for i, v := range instances {
			if v.PID == pid {
				chosen = i
				break
			}
		}
	} else if len(instances) > 0 {
		chosen = 0
	}
	if chosen < 0 {
		return agentResponse{}, fmt.Errorf("没有找到该便携目录下运行中的软件实例；转写无需界面，可用 transcribe 或 batch")
	}
	name := instances[chosen].Pipe
	var handle uintptr = ^uintptr(0)
	var lastError error
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		win(kernel, "WaitNamedPipeW", uintptr(unsafe.Pointer(wide(name))), 100)
		handle, _, lastError = kernel.NewProc("CreateFileW").Call(uintptr(unsafe.Pointer(wide(name))), 0xc0000000, 0, 0, 3, 0, 0)
		if handle != ^uintptr(0) {
			break
		}
		if lastError == syscall.Errno(5) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if handle == ^uintptr(0) {
		return sendAgentFile(root, instances[chosen], req)
	}
	file := os.NewFile(handle, "KetingAgent")
	defer file.Close()
	if err := json.NewEncoder(file).Encode(req); err != nil {
		return agentResponse{}, err
	}
	var response agentResponse
	err := json.NewDecoder(io.LimitReader(file, 16<<20)).Decode(&response)
	return response, err
}

func (w *window) startAgentServer() func() {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return func() {}
	}
	executable, _ := os.Executable()
	instance := agentInstance{PID: os.Getpid(), Pipe: fmt.Sprintf(`\\.\pipe\Keting-%d-%s`, os.Getpid(), hex.EncodeToString(random)), Started: time.Now().UTC().Format(time.RFC3339Nano), Executable: executable}
	instance.Token = hex.EncodeToString(random)
	w.agentInstance = instance
	dir := filepath.Join(w.root, ".runtime", "agents")
	if os.MkdirAll(dir, 0755) != nil {
		return func() {}
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.json", instance.PID))
	for _, folder := range []string{"requests", "replies"} {
		if os.MkdirAll(filepath.Join(agentRPCDir(w.root, instance.PID), folder), 0700) != nil {
			return func() {}
		}
	}
	raw, _ := json.Marshal(instance)
	// Restrict pipe access to the object's owner and SYSTEM, and reject remote clients.
	var descriptor uintptr
	sid, err := currentUserSID()
	if err != nil {
		return func() {}
	}
	if win(securityDLL, "ConvertStringSecurityDescriptorToSecurityDescriptorW", uintptr(unsafe.Pointer(wide("D:P(A;;GA;;;SY)(A;;GA;;;"+sid+")"))), 1, uintptr(unsafe.Pointer(&descriptor)), 0) == 0 {
		return func() {}
	}
	type securityAttributes struct {
		length     uint32
		descriptor uintptr
		inherit    int32
	}
	attributes := securityAttributes{length: 24, descriptor: descriptor}
	w.agentRequests = make(chan agentCall, 16)
	stopped := make(chan struct{})
	go func() {
		defer win(kernel, "LocalFree", descriptor)
		for {
			select {
			case <-stopped:
				return
			default:
			}
			handle, _, pipeError := kernel.NewProc("CreateNamedPipeW").Call(uintptr(unsafe.Pointer(wide(instance.Pipe))), 3, 8, 1, 65536, 65536, 5000, uintptr(unsafe.Pointer(&attributes)))
			if handle == ^uintptr(0) {
				fmt.Fprintln(os.Stderr, "Agent pipe:", pipeError)
				return
			}
			connected, _, connectErr := kernel.NewProc("ConnectNamedPipe").Call(handle, 0)
			if connected == 0 && connectErr != syscall.Errno(535) {
				win(kernel, "CloseHandle", handle)
				return
			}
			file := os.NewFile(handle, "KetingAgentServer")
			var request agentRequest
			if err := json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&request); err == nil {
				if request.Options == nil {
					request.Options = map[string]string{}
				}
				call := agentCall{request, make(chan agentResponse, 1)}
				select {
				case w.agentRequests <- call:
					win(user, "PostMessageW", w.hwnd, 0x8003, 0, 0)
					select {
					case response := <-call.reply:
						_ = json.NewEncoder(file).Encode(response)
					case <-time.After(30 * time.Second):
						_ = json.NewEncoder(file).Encode(agentError("timeout", fmt.Errorf("软件主线程响应超时")))
					}
				case <-stopped:
					file.Close()
					return
				}
			}
			win(kernel, "FlushFileBuffers", handle)
			win(kernel, "DisconnectNamedPipe", handle)
			file.Close()
		}
	}()
	_ = os.WriteFile(path, raw, 0600)
	w.tickAgentFiles()
	return func() { close(stopped); _ = os.Remove(path); _ = os.Remove(agentSnapshotPath(w.root, instance.PID)) }
}
