// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"golang.org/x/sys/unix"
)

func TestReplacedMappedBridge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, bridgeName)
	if err := os.WriteFile(path, make([]byte, os.Getpagesize()), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := unix.Mmap(int(f.Fd()), 0, os.Getpagesize(), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Munmap(b)
	var format *elf.FormatError
	if _, _, err := findBridge(os.Getpid()); !errors.As(err, &format) {
		t.Fatalf("mapped non-ELF bridge: %v", err)
	}
	before, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(dir, "new-bridge")
	if err := os.WriteFile(replacement, []byte("different image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := findBridge(os.Getpid()); err == nil || !strings.Contains(err.Error(), "was deleted") {
		t.Fatalf("expected kernel's deleted mapping, got %v", err)
	}
	if _, _, err := findMappedBridge(bytes.NewReader(before)); err == nil || !strings.Contains(err.Error(), "no longer matches") {
		t.Fatalf("expected stale mapping to be rejected before reading replacement ELF, got %v", err)
	}
}

func TestInvalidMappingMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "path with spaces", bridgeName)
	for _, tc := range []struct {
		mapping string
		want    string
	}{
		{"bad-fields", "invalid Linux mapping"},
		{"1000-2000 r-xp bad-offset 00:01 1", "bad-offset"},
		{"invalid-2000 r-xp 0000 00:01 1", "invalid syntax"},
		{"1000-2000 r-xp 0000 00:01 1", path},
	} {
		if _, _, err := findMappedBridge(strings.NewReader(tc.mapping + " " + path)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("mapping %q: %v", tc.mapping, err)
		}
	}
	// Similar library names and a later segment of the bridge are not its header.
	other := filepath.Join(filepath.Dir(path), "old-"+filepath.Base(path))
	for _, row := range []string{path + ".bak", other, other + " (deleted)", "1000-2000 r-xp 1000 00:01 1 " + path} {
		if _, _, err := findMappedBridge(strings.NewReader(row)); !errors.Is(err, errNotLoaded) {
			t.Errorf("unexpected bridge match for %q: %v", row, err)
		}
	}
	if _, _, err := findMappedBridge(iotest.ErrReader(os.ErrPermission)); !errors.Is(err, os.ErrPermission) {
		t.Errorf("unreadable maps: %v", err)
	}
}

func TestSupervisorSocket(t *testing.T) {
	address := filepath.Join(t.TempDir(), "host.sock")
	ln, err := net.Listen("unix", address)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	t.Run("already in use", func(t *testing.T) {
		report, err := os.CreateTemp(t.TempDir(), "engine-status")
		if err != nil {
			t.Fatal(err)
		}
		defer report.Close()
		cmd := exec.CommandContext(t.Context(), buildGoHost(t), "--supervise", address, "/bin/true")
		cmd.ExtraFiles = []*os.File{report}
		out, err := cmd.CombinedOutput()
		if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), address) {
			t.Fatalf("starting second supervisor: %v, %s", err, out)
		}
		if got, err := os.ReadFile(report.Name()); err != nil || len(got) != 0 {
			t.Fatalf("rejected supervisor reported engine status %q: %v", got, err)
		}
	})
	t.Run("failed attaches release the connection", func(t *testing.T) {
		done := make(chan struct{})
		go func() {
			// Linux reserves PIDs well below this value.
			acceptHostDebugger(ln, 2147483647)
			close(done)
		}()
		defer func() { ln.Close(); <-done }()
		for range 2 {
			conn, err := net.DialTimeout("unix", address, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			var b [1]byte
			_, err = conn.Read(b[:])
			conn.Close()
			if !errors.Is(err, io.EOF) {
				t.Fatalf("expected the rejected debugger connection to close: %v", err)
			}
		}
	})
}

func TestWaiterReportsEnginePIDAndStatus(t *testing.T) {
	helper := buildGoHost(t)
	for _, tc := range []struct {
		script string
		code   int
	}{
		{"exit 0", 0},
		{"exit 23", 23},
		{"kill -TERM $$", 128 + int(syscall.SIGTERM)},
	} {
		t.Run(tc.script, func(t *testing.T) {
			status, err := os.CreateTemp(t.TempDir(), "status")
			if err != nil {
				t.Fatal(err)
			}
			defer status.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, helper, "--supervise", "--wait", "/bin/sh", "-c", "echo $$; "+tc.script)
			cmd.ExtraFiles = []*os.File{status}
			out, err := cmd.Output()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
				t.Fatalf("waiter status: %v", err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
			if err != nil || pid <= 0 || pid == cmd.Process.Pid {
				t.Fatalf("engine PID %q (waiter %d)", out, cmd.Process.Pid)
			}
			if got, err := os.ReadFile(status.Name()); err != nil || string(got) != fmt.Sprintf("%d\n%d\n", pid, tc.code) {
				t.Fatalf("engine PID %d, waiter report %q: %v", pid, got, err)
			}
		})
	}
	t.Run("cancel running engine", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		cmd := exec.CommandContext(ctx, helper, "--supervise", "--wait", "/bin/sleep", "60")
		cmd.ExtraFiles = []*os.File{w}
		err = cmd.Start()
		w.Close()
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cmd.ProcessState == nil {
				cancel()
				cmd.Wait()
			}
		}()
		status := bufio.NewReader(r)
		var pid, code int
		if _, err := fmt.Fscanln(status, &pid); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fscanln(status, &code)
		waitErr := cmd.Wait()
		if err != nil || code != 128+int(syscall.SIGKILL) || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("termination report %d, %v; waiter %v", code, err, waitErr)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("engine %d was not reaped: %v", pid, err)
		}
	})
}

func TestRunEngineFailure(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	missing := filepath.Join(t.TempDir(), "missing-engine")
	if code, err := runEngine(ctx, w, []string{missing}); code != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing engine: (%d, %v)", code, err)
	}
	if code, err := runEngine(ctx, w, []string{"/bin/sleep", "60"}); code != 1 || !errors.Is(err, syscall.EPIPE) {
		t.Fatalf("cannot report engine PID: (%d, %v)", code, err)
	}
}
