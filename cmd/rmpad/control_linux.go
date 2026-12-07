//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// SessionStatus is exposed over control.sock, `rmpad status --json`, and
// written atomically to $XDG_RUNTIME_DIR/rmpad/state.json for event-driven
// watchers (desktop GUI and Omarchy bar plugin).
type SessionStatus struct {
	Running     bool   `json:"running"`
	PID         int    `json:"pid"`
	Connected   bool   `json:"connected"`
	Waiting     bool   `json:"waiting"`
	TabletName  string `json:"tablet_name"`
	Transport   string `json:"transport"`
	Orientation string `json:"orientation"`
	TargetKind  string `json:"target_kind"`
	TargetValue string `json:"target_value"`
	TargetLabel string `json:"target_label"`
	MappedRect  string `json:"mapped_rect"`
	Visible     bool   `json:"visible"`
	Error       string `json:"error,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

type controlRequest struct {
	Cmd     string      `json:"cmd"` // "status", "set_target", "stop"
	Target  *TargetSpec `json:"target,omitempty"`
	Stretch *bool       `json:"stretch,omitempty"`
}

type controlResponse struct {
	OK     bool           `json:"ok"`
	Error  string         `json:"error,omitempty"`
	Status *SessionStatus `json:"status,omitempty"`
}

func runtimeDir() string {
	if p := strings.TrimSpace(os.Getenv("RMPAD_RUNTIME_DIR")); p != "" {
		return p
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		return filepath.Join(xdg, "rmpad")
	}
	if state := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); state != "" {
		return filepath.Join(state, "rmpad")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "rmpad")
}

func controlSocketPath() string { return filepath.Join(runtimeDir(), "control.sock") }
func stateFilePath() string     { return filepath.Join(runtimeDir(), "state.json") }
func logFilePath() string       { return filepath.Join(runtimeDir(), "rmpad.log") }

func writeStateFile(st SessionStatus) {
	dir := runtimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	st.UpdatedAt = time.Now().UnixMilli()
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	path := stateFilePath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

type sessionController struct {
	mu          sync.Mutex
	status      SessionStatus
	ln          net.Listener
	onSetTarget func(TargetSpec, *bool) error
	onStop      func()
	closeOnce   sync.Once
}

func newSessionController(initial SessionStatus, onSetTarget func(TargetSpec, *bool) error, onStop func()) (*sessionController, error) {
	dir := runtimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	sock := controlSocketPath()
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(sock, 0o600)

	initial.Running = true
	initial.PID = os.Getpid()

	sc := &sessionController{
		status:      initial,
		ln:          ln,
		onSetTarget: onSetTarget,
		onStop:      onStop,
	}
	writeStateFile(initial)
	go sc.serve()
	return sc, nil
}

func (sc *sessionController) Update(fn func(*SessionStatus)) {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	fn(&sc.status)
	st := sc.status
	sc.mu.Unlock()
	writeStateFile(st)
}

func (sc *sessionController) Snapshot() SessionStatus {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.status
}

func (sc *sessionController) Close(finalErr string) {
	if sc == nil {
		return
	}
	sc.closeOnce.Do(func() {
		if sc.ln != nil {
			_ = sc.ln.Close()
		}
		_ = os.Remove(controlSocketPath())
		sc.mu.Lock()
		st := sc.status
		sc.mu.Unlock()
		st.Running = false
		st.Connected = false
		st.Waiting = false
		st.PID = 0
		st.Error = finalErr
		writeStateFile(st)
	})
}

func (sc *sessionController) serve() {
	for {
		conn, err := sc.ln.Accept()
		if err != nil {
			return
		}
		go sc.handleConn(conn)
	}
}

func (sc *sessionController) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		return
	}
	var req controlRequest
	if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
		_ = writeControlResp(conn, controlResponse{OK: false, Error: err.Error()})
		return
	}

	switch req.Cmd {
	case "status":
		st := sc.Snapshot()
		_ = writeControlResp(conn, controlResponse{OK: true, Status: &st})
	case "set_target":
		if req.Target == nil {
			_ = writeControlResp(conn, controlResponse{OK: false, Error: "missing target"})
			return
		}
		if sc.onSetTarget != nil {
			if err := sc.onSetTarget(*req.Target, req.Stretch); err != nil {
				_ = writeControlResp(conn, controlResponse{OK: false, Error: err.Error()})
				return
			}
		}
		st := sc.Snapshot()
		_ = writeControlResp(conn, controlResponse{OK: true, Status: &st})
	case "stop":
		_ = writeControlResp(conn, controlResponse{OK: true})
		if sc.onStop != nil {
			go sc.onStop()
		}
	default:
		_ = writeControlResp(conn, controlResponse{OK: false, Error: "unknown command: " + req.Cmd})
	}
}

func writeControlResp(conn net.Conn, resp controlResponse) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = conn.Write(data)
	return err
}

func sendControlRequest(req controlRequest) (controlResponse, error) {
	conn, err := net.DialTimeout("unix", controlSocketPath(), 1500*time.Millisecond)
	if err != nil {
		return controlResponse{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))

	data, err := json.Marshal(req)
	if err != nil {
		return controlResponse{}, err
	}
	data = append(data, '\n')
	if _, err := conn.Write(data); err != nil {
		return controlResponse{}, err
	}
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return controlResponse{}, err
		}
		return controlResponse{}, errors.New("empty response from rmpad daemon")
	}
	var resp controlResponse
	if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
		return controlResponse{}, err
	}
	return resp, nil
}

func queryRunningStatus() (SessionStatus, bool) {
	resp, err := sendControlRequest(controlRequest{Cmd: "status"})
	if err != nil || !resp.OK || resp.Status == nil {
		// If a stale socket or running state file exists from a crashed process,
		// clean it up so watchers don't stay stuck showing "running".
		if data, rerr := os.ReadFile(stateFilePath()); rerr == nil {
			var st SessionStatus
			if json.Unmarshal(data, &st) == nil && st.Running {
				st.Running = false
				st.Connected = false
				st.Waiting = false
				st.PID = 0
				writeStateFile(st)
			}
		}
		_ = os.Remove(controlSocketPath())
		return SessionStatus{}, false
	}
	return *resp.Status, true
}

func stopRunningSession() error {
	st, running := queryRunningStatus()
	if !running {
		return nil
	}
	_, _ = sendControlRequest(controlRequest{Cmd: "stop"})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, alive := queryRunningStatus(); !alive {
			return nil
		}
		time.Sleep(60 * time.Millisecond)
	}
	if st.PID > 0 {
		_ = syscall.Kill(st.PID, syscall.SIGTERM)
		time.Sleep(150 * time.Millisecond)
	}
	_ = os.Remove(controlSocketPath())
	writeStateFile(SessionStatus{Running: false})
	return nil
}

func startDetachedDaemon(args []string) (SessionStatus, error) {
	exe, err := os.Executable()
	if err != nil {
		return SessionStatus{}, err
	}
	dir := runtimeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return SessionStatus{}, err
	}
	logFile, err := os.OpenFile(logFilePath(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return SessionStatus{}, err
	}
	defer logFile.Close()

	devNull, err := os.Open(os.DevNull)
	if err == nil {
		defer devNull.Close()
	}

	cmd := exec.Command(exe, args...)
	cmd.Stdin = devNull
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		return SessionStatus{}, fmt.Errorf("start background rmpad: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()

	// Wait up to 10s (SSH tunnel handshake can take a few seconds) for the
	// control socket to appear, aborting immediately if the daemon exits early.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st, ok := queryRunningStatus(); ok && st.PID == pid {
			return st, nil
		}
		if syscall.Kill(pid, 0) != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Read last line of log file for a clear error message.
	if b, err := os.ReadFile(logFilePath()); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			return SessionStatus{}, errors.New(strings.TrimSpace(lines[len(lines)-1]))
		}
	}
	return SessionStatus{}, errors.New("rmpad failed to start")
}
