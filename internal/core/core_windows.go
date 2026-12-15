package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"github.com/ryanzhangtianran/Connaio/internal/run"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const coreExe = "connaio-core.exe"

// controlAddr is the child's named pipe, the core takes -ext-ctl-pipe on Windows. Its name is random
// per start: a predictable one could be taken first by another user, who would then get the config.
func controlAddr(string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return `\\.\pipe\connaio-` + hex.EncodeToString(b)
}

// childEnv limits the child's pipe to this user (the core's default lets every local user in).
func childEnv() []string {
	u, err := user.Current()
	if err != nil {
		return nil
	}
	return append(os.Environ(), "LISTEN_NAMEDPIPE_SDDL=D:P(A;;GA;;;SY)(A;;GA;;;"+u.Uid+")")
}

func controlArgs(addr string) []string { return []string{"-ext-ctl-pipe", addr} }

func lockControl(string) {} // the pipe's ACL is set by childEnv

// dialControl reaches the core's named pipe.
func dialControl(ctx context.Context, addr string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, addr)
}

// stopStale ends the core recorded in pidFile if it is still running.
func stopStale(pidFile string) {
	pid, ok := stalePid(pidFile)
	if !ok {
		return
	}
	defer os.Remove(pidFile)
	// only kill it if the pid still belongs to a connaio-core (pids get reused)
	out, err := run.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH").Output()
	if err != nil || !strings.Contains(strings.ToLower(string(out)), `"`+coreExe+`"`) {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

// stop kills the child outright: Windows has no SIGTERM, and the child never runs TUN.
func stop(cmd *exec.Cmd, exited <-chan struct{}) {
	_ = cmd.Process.Kill()
	<-exited
}

func tryLock(f *os.File) (bool, error) {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err == windows.ERROR_LOCK_VIOLATION {
		return false, nil
	}
	return err == nil, err
}
