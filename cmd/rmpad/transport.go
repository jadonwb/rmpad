package main

import (
	"fmt"
	"net"
	"os/exec"
	"time"
)

type tunnel struct {
	addr string
	cmd  *exec.Cmd
}

func (t *tunnel) Close() {
	if t != nil && t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
		_ = t.cmd.Wait()
	}
}

func pickFreeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// startSSHTunnel opens an encrypted SSH local port-forward from a random local
// loopback port to 127.0.0.1:<remotePort> on sshHost.
func startSSHTunnel(sshHost string, remotePort int) (*tunnel, error) {
	localPort, err := pickFreeLocalPort()
	if err != nil {
		return nil, err
	}
	localAddr := fmt.Sprintf("127.0.0.1:%d", localPort)
	forward := fmt.Sprintf("%s:127.0.0.1:%d", localAddr, remotePort)

	cmd := exec.Command(
		"ssh",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=10",
		"-o", "ServerAliveCountMax=3",
		"-N",
		"-L", forward,
		sshHost,
	)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ssh tunnel: %w", err)
	}

	// Wait up to 8s for ssh to bind the local forwarded port.
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", localAddr, 150*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return &tunnel{addr: localAddr, cmd: cmd}, nil
		}
		if cmd.ProcessState != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return nil, fmt.Errorf("ssh tunnel to %s:%d failed to become ready (is Pad Mode open on the tablet?)", sshHost, remotePort)
}

func testSSHConnection(sshHost string) error {
	cmd := exec.Command(
		"ssh",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=4",
		sshHost,
		"true",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(out)
		if msg != "" {
			return fmt.Errorf("SSH failed: %s", msg)
		}
		return fmt.Errorf("SSH failed: %w", err)
	}
	return nil
}

func testTCPConnection(addr string) error {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return fmt.Errorf("TCP connect to %s failed: %w", addr, err)
	}
	_ = c.Close()
	return nil
}
