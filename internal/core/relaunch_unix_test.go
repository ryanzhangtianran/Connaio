//go:build unix

package core

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ryanzhangtianran/Connaio/internal/daemon"
)

// TestDaemonRelaunch uses a private, unprivileged core, never the installed
// service. Each GUI instance must release both listeners before the next one.
func TestDaemonRelaunch(t *testing.T) {
	bin := os.Getenv("CONNAIO_CORE")
	if bin == "" {
		t.Skip("CONNAIO_CORE not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "connaio-relaunch-") // macOS limits Unix socket path length
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "test.sock")
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(daemon.BootConfig), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, bin, "-d", dir, "-ext-ctl-unix", socket)
	cmd.Env = append(os.Environ(), "CONNAIO_SOCKET_UID="+strconv.Itoa(os.Getuid()))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	guiDir := t.TempDir()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cfg := []byte(fmt.Sprintf("mixed-port: %d\nallow-lan: false\nrules:\n  - MATCH,DIRECT\n", port))
	for i := 1; i <= 10; i++ {
		c := New(guiDir)
		if err := c.BeginSession(ctx); err != nil {
			t.Fatal(err)
		}
		if err := c.Attach(ctx, socket, ""); err != nil {
			t.Fatal(err)
		}
		if err := c.Reload(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		conn, err := net.DialTimeout("tcp4", addr, time.Second)
		if err != nil {
			t.Fatalf("cycle %d: opening TCP: %v", i, err)
		}
		conn.Close()
		if udp, err := net.ListenPacket("udp4", addr); err == nil {
			udp.Close()
			t.Fatalf("cycle %d: missing UDP listener", i)
		}
		if err := c.Shutdown([]byte(daemon.BootConfig)); err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
		tcp, err := net.Listen("tcp4", addr)
		if err != nil {
			t.Fatalf("cycle %d: TCP still busy: %v", i, err)
		}
		tcp.Close()
		udp, err := net.ListenPacket("udp4", addr)
		if err != nil {
			t.Fatalf("cycle %d: UDP still busy: %v", i, err)
		}
		udp.Close()
		if _, err := c.Version(ctx); err != nil {
			t.Fatalf("cycle %d: daemon gone: %v", i, err)
		}
	}
	t.Log("10 consecutive sessions released and reclaimed the same loopback TCP/UDP port")
}
