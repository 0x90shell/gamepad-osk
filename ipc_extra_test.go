package main

import (
	"net"
	"os"
	"testing"
	"time"
)

// Leaves a socket file with no listener, as a killed process does
// (Go unlinks on close, so turn that off)
func staleSocket(t *testing.T) {
	t.Helper()
	l, err := net.Listen("unix", sockPath) //nolint:noctx // Unix socket, no context needed
	if err != nil {
		t.Fatal(err)
	}
	ul, ok := l.(*net.UnixListener)
	if !ok {
		t.Fatalf("listener is %T, not a unix listener", l)
	}
	ul.SetUnlinkOnClose(false)
	_ = ul.Close()
	if _, err := os.Stat(sockPath); err != nil {
		t.Fatalf("socket file not left behind: %v", err)
	}
	if IPCSend("ping") {
		t.Fatal("a stale socket accepted a connection")
	}
}

// A crash leaves the socket file: Start removes it and commands work
func TestIPCStartReplacesStaleSocket(t *testing.T) {
	useTempSocket(t)
	staleSocket(t)
	_, got := startTestServer(t) // fails the test if Start returns an error
	if !IPCSend("toggle") {
		t.Fatal("no server answering after Start replaced the stale socket")
	}
	waitCommand(t, got, "toggle", time.Second)
}

// canRemoveSocket: true for our file, false for a missing path or another
// user's (/etc/passwd; skipped as root)
func TestCanRemoveSocket(t *testing.T) {
	useTempSocket(t)
	if canRemoveSocket(sockPath) {
		t.Error("canRemoveSocket is true for a path that does not exist")
	}
	staleSocket(t)
	if !canRemoveSocket(sockPath) {
		t.Error("canRemoveSocket is false for a socket file we own")
	}
	if os.Getuid() == 0 {
		t.Skip("running as root: every file can be removed")
	}
	if canRemoveSocket("/etc/passwd") {
		t.Error("canRemoveSocket is true for a root-owned file")
	}
}

// socketOwnedByOther is the mirror (main.go refuses a start under sudo)
func TestSocketOwnedByOther(t *testing.T) {
	useTempSocket(t)
	if socketOwnedByOther(sockPath) {
		t.Error("true for a path that does not exist")
	}
	staleSocket(t)
	if socketOwnedByOther(sockPath) {
		t.Error("true for a socket we own")
	}
	if os.Getuid() == 0 {
		t.Skip("running as root: socketOwnedByOther is always false")
	}
	if !socketOwnedByOther("/etc/passwd") {
		t.Error("false for a root-owned file")
	}
}
