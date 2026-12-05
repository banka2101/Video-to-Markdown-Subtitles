package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type agentEnvelope struct {
	Token   string       `json:"token"`
	Request agentRequest `json:"request"`
}

var agentFileName = regexp.MustCompile(`^[a-f0-9]{32}\.json$`)

func agentRPCDir(root string, pid int) string {
	return filepath.Join(root, ".runtime", "agents", fmt.Sprintf("%d-rpc", pid))
}
func agentSnapshotPath(root string, pid int) string {
	return filepath.Join(root, ".runtime", "agents", fmt.Sprintf("%d.state.json", pid))
}

func sendAgentFile(root string, instance agentInstance, req agentRequest) (agentResponse, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return agentResponse{}, err
	}
	id := hex.EncodeToString(random[:])
	dir := agentRPCDir(root, instance.PID)
	requestPath := filepath.Join(dir, "requests", id+".json")
	replyPath := filepath.Join(dir, "replies", id+".json")
	payload, _ := json.Marshal(agentEnvelope{instance.Token, req})
	if err := os.WriteFile(requestPath+".new", payload, 0600); err != nil {
		return agentResponse{}, err
	}
	if err := os.Rename(requestPath+".new", requestPath); err != nil {
		_ = os.Remove(requestPath + ".new")
		return agentResponse{}, err
	}
	defer os.Remove(replyPath)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(replyPath)
		if err == nil {
			var response agentResponse
			if json.Unmarshal(raw, &response) == nil {
				return response, nil
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	_ = os.Remove(requestPath)
	return agentResponse{}, fmt.Errorf("本机命令响应超时；请查询 status 后再决定是否重试，超时不代表操作未执行")
}

func (w *window) tickAgentFiles() {
	if w.agentInstance.PID == 0 {
		return
	}
	if time.Since(w.agentHeartbeat) > 500*time.Millisecond {
		snapshot := w.agentState()
		snapshot["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		raw, _ := json.Marshal(snapshot)
		path := agentSnapshotPath(w.root, w.agentInstance.PID)
		if os.WriteFile(path+".new", raw, 0600) == nil {
			_ = os.Rename(path+".new", path)
		}
		w.agentHeartbeat = time.Now()
	}
	dir := agentRPCDir(w.root, w.agentInstance.PID)
	requests, _ := os.ReadDir(filepath.Join(dir, "requests"))
	handled := 0
	for _, file := range requests {
		if handled >= 8 {
			break
		}
		if file.IsDir() || !agentFileName.MatchString(file.Name()) {
			continue
		}
		requestPath := filepath.Join(dir, "requests", file.Name())
		info, err := file.Info()
		if err != nil || info.Size() > 1<<20 {
			continue
		}
		raw, err := os.ReadFile(requestPath)
		if err != nil {
			continue
		}
		var envelope agentEnvelope
		if json.Unmarshal(raw, &envelope) != nil || envelope.Token != w.agentInstance.Token {
			continue
		}
		if err := os.Rename(requestPath, requestPath+".processing"); err != nil {
			continue
		}
		response := w.applyAgent(envelope.Request)
		replyPath := filepath.Join(dir, "replies", file.Name())
		reply, _ := json.Marshal(response)
		if os.WriteFile(replyPath+".new", reply, 0600) == nil {
			_ = os.Rename(replyPath+".new", replyPath)
		}
		_ = os.Remove(requestPath + ".processing")
		handled++
	}
}
