//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"
	"syscall"
)

const (
	// Backend -> Frontend
	appMsgStatus      uint32 = 1
	appMsgOrientation uint32 = 2
	appMsgListenAddr  uint32 = 3

	// Frontend -> Backend
	appMsgRequestState   uint32 = 100
	appMsgSetOrientation uint32 = 101

	// AppLoad coordinator shutdown message
	appMsgSysTerminate uint32 = 0xFFFFFFFF
)

type appLoadConn struct {
	fd     int
	sendMu sync.Mutex
}

func dialAppLoad(socketPath string) (*appLoadConn, error) {
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_SEQPACKET, 0)
	if err != nil {
		return nil, fmt.Errorf("appload socket: %w", err)
	}
	if err := syscall.Connect(fd, &syscall.SockaddrUnix{Name: socketPath}); err != nil {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("appload connect %s: %w", socketPath, err)
	}
	return &appLoadConn{fd: fd}, nil
}

func (c *appLoadConn) Send(mtype uint32, contents string) error {
	if c == nil {
		return nil
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()

	var header [8]byte
	binary.LittleEndian.PutUint32(header[0:4], mtype)
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(contents)))
	if _, err := syscall.Write(c.fd, header[:]); err != nil {
		return err
	}
	if len(contents) > 0 {
		if _, err := syscall.Write(c.fd, []byte(contents)); err != nil {
			return err
		}
	}
	return nil
}

func (c *appLoadConn) Recv() (uint32, string, error) {
	var header [8]byte
	n, err := syscall.Read(c.fd, header[:])
	if err != nil {
		return 0, "", err
	}
	if n == 0 {
		return 0, "", io.EOF
	}
	if n < 8 {
		return 0, "", fmt.Errorf("short appload header: %d bytes", n)
	}
	mtype := binary.LittleEndian.Uint32(header[0:4])
	length := binary.LittleEndian.Uint32(header[4:8])

	// AppLoad always sends a second SEQPACKET datagram even when length == 0.
	// Dequeue it with at least a 1-byte buffer so it is never misread as EOF.
	bufLen := int(length)
	if bufLen == 0 {
		bufLen = 1
	}
	payload := make([]byte, bufLen)
	pn, err := syscall.Read(c.fd, payload)
	if err != nil {
		return 0, "", err
	}
	return mtype, string(payload[:pn]), nil
}

func (c *appLoadConn) Close() error {
	if c == nil {
		return nil
	}
	return syscall.Close(c.fd)
}
