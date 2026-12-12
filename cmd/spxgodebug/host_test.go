// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-delve/delve/pkg/proc"
)

var (
	hostTestDir    = filepath.Join("..", "..", "tools", "vscode-spx-debug", "test")
	goHostPath     string
	goHostBuild    sync.Once
	goHostBuildErr error
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "spxgodebug-test-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	goHostPath = filepath.Join(dir, "spxgodebug")
	m.Run()
}

func buildGoHost(t *testing.T) string {
	t.Helper()
	goHostBuild.Do(func() {
		args := []string{goHostPath}
		if mode := testing.CoverMode(); mode != "" {
			// go test collects the child process counters from its GOCOVERDIR.
			args = append(args, "-covermode="+mode)
		}
		cmd := exec.CommandContext(t.Context(), "./build.sh", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			goHostBuildErr = fmt.Errorf("building helper: %w\n%s", err, out)
		}
	})
	if goHostBuildErr != nil {
		t.Fatal(goHostBuildErr)
	}
	return goHostPath
}

func runTestCommand(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, out)
	}
}

func buildMarkerLibrary(t *testing.T, path string, flags ...string) {
	t.Helper()
	link := "-dynamiclib"
	if runtime.GOOS == "linux" {
		link = "-shared"
	}
	cmd := exec.CommandContext(t.Context(), "cc", append([]string{link, "-fPIC", "-x", "c", "-", "-o", path}, flags...)...)
	cmd.Stdin = strings.NewReader("void marker(void) {}")
	runTestCommand(t, cmd)
}

// Both native fixtures announce readiness before the test inspects their mappings.
func startTestHost(t *testing.T, cmd *exec.Cmd) *bufio.Reader {
	t.Helper()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	r := bufio.NewReader(out)
	if line, err := r.ReadString('\n'); line != "ready\n" || err != nil {
		t.Fatalf("fixture startup: %q, %v", line, err)
	}
	return r
}

func TestFindBridge(t *testing.T) {
	// Compare the kernel's mapping with the dynamic loader's own address.
	dir, err := os.MkdirTemp(t.TempDir(), "engine with spaces")
	if err != nil {
		t.Fatal(err)
	}
	ext := ".dylib"
	var flags []string
	if runtime.GOOS == "linux" {
		// A nonzero ELF virtual address distinguishes the load bias Delve
		// expects from the address of the ELF header in memory.
		ext, flags = ".so", []string{"-Wl,-Ttext-segment=0x2000000"}
	}
	image := filepath.Join(dir, "gdspx-"+runtime.GOOS+"-"+runtime.GOARCH+ext)
	buildMarkerLibrary(t, image, flags...)
	host := filepath.Join(dir, "engine")
	cc := exec.CommandContext(t.Context(), "cc", "-x", "c", "-", "-o", host, "-ldl")
	cc.Stdin = strings.NewReader(`#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdio.h>
#ifdef __linux__
#include <link.h>
#endif
int main(int argc, char **argv) {
    puts("ready");
    fflush(stdout);
    if (getchar() == EOF) return 1;
    void *lib = dlopen(argv[1], RTLD_NOW);
#ifdef __linux__
    struct link_map *map;
    if (!lib || dlinfo(lib, RTLD_DI_LINKMAP, &map)) return 1;
    printf("0x%lx\n", (unsigned long)map->l_addr);
#else
    Dl_info info;
    if (!lib || !dladdr(dlsym(lib, "marker"), &info)) return 1;
    printf("%p\n", info.dli_fbase);
#endif
    fflush(stdout);
    getchar();
    return 0;
}`)
	runTestCommand(t, cc)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	engine := exec.CommandContext(ctx, host, image)
	in, err := engine.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	r := startTestHost(t, engine)
	defer func() { in.Close(); engine.Wait() }()
	if _, _, err := findBridge(engine.Process.Pid); !errors.Is(err, errNotLoaded) {
		t.Fatalf("before dlopen: %v", err)
	}
	if _, err := fmt.Fprint(in, "x"); err != nil {
		t.Fatal(err)
	}
	var base uint64
	if _, err := fmt.Fscanf(r, "0x%x\n", &base); err != nil {
		t.Fatal(err)
	}
	path, address, err := findBridge(engine.Process.Pid)
	resolved, _ := filepath.EvalSymlinks(image)
	if err != nil || path != resolved || address != base {
		t.Fatalf("got (%q, %#x, %v), want (%q, %#x)", path, address, err, resolved, base)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestAttachWaitsForBridge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := serve(os.Getpid(), stdio{Reader: strings.NewReader(""), Writer: io.Discard})
		if elapsed := time.Since(start); !errors.Is(err, errNotLoaded) || elapsed != 15*time.Second {
			t.Fatalf("waiting for an unloaded bridge took %v: %v", elapsed, err)
		}
	})
}

func TestBridgeSymbols(t *testing.T) {
	dir := t.TempDir()
	binary := proc.NewBinaryInfo(runtime.GOOS, runtime.GOARCH, true)
	t.Cleanup(func() { binary.Close() })
	// Delve requires an executable as its first image, before any libraries.
	if err := binary.LoadBinaryInfo(buildGoHost(t), 0x100000000, nil); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(hostTestDir, "testdata", "bridge.go")
	build := func(name, flags string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		cmd := exec.CommandContext(t.Context(), "go", "build", "-buildmode=c-shared", "-ldflags="+flags, "-o", path, fixture)
		runTestCommand(t, cmd)
		return path
	}
	bridge := build("bridge", "-w=false -compressdwarf=false")
	if err := loadGoImage(binary, bridge, 0x200000000); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "linked-bridge")
	if err := os.Symlink(bridge, alias); err != nil {
		t.Fatal(err)
	}
	// Both a repeated attach and an editor alias must reuse the mapped image.
	for _, path := range []string{bridge, alias} {
		if err := loadGoImage(binary, path, 0x200000000); err != nil || len(binary.Images) != 2 {
			t.Fatalf("reuse %s: %v, images %d", path, err, len(binary.Images))
		}
	}
	stripped := build(bridgeName, "-s -w")
	if err := loadGoImage(binary, stripped, 0x300000000); err == nil {
		t.Fatal("accepted a stripped Go bridge")
	}
	if os.Getenv("SPX_TEST_GO_HOST") == "1" {
		t.Run("detach from a stripped host", func(t *testing.T) { checkStrippedAttach(t, stripped) })
	}
	broken := filepath.Join(dir, "broken")
	if err := loadGoImage(binary, broken, 0); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing bridge: %v", err)
	}
	if err := os.WriteFile(broken, []byte("not a native image"), 0600); err != nil {
		t.Fatal(err)
	}
	// Delve caches image load errors. Both attempts must report the failure.
	for range 2 {
		if err := loadGoImage(binary, broken, 0); err == nil {
			t.Fatal("accepted an unreadable bridge")
		}
	}
	// A C library can have valid DWARF without containing any Go functions.
	cBridge := filepath.Join(dir, "native")
	buildMarkerLibrary(t, cBridge, "-g")
	if err := loadGoImage(binary, cBridge, 0x400000000); err == nil {
		t.Fatal("accepted a C bridge as Go DWARF")
	}
}

func checkStrippedAttach(t *testing.T, bridge string) {
	t.Helper()
	dir := t.TempDir()
	host := filepath.Join(dir, "host")
	cc := exec.CommandContext(t.Context(), "cc", "-g0", filepath.Join(hostTestDir, "testdata", "host.c"), "-ldl", "-o", host)
	runTestCommand(t, cc)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	engine := exec.CommandContext(ctx, host, bridge)
	engine.Dir = dir
	startTestHost(t, engine)
	err := serve(engine.Process.Pid, stdio{Reader: strings.NewReader(""), Writer: io.Discard})
	realBridge, pathErr := filepath.EvalSymlinks(bridge)
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	if err == nil || !strings.Contains(err.Error(), realBridge) || !strings.Contains(err.Error(), "SPX_GO_DEBUG=1 make install") {
		t.Fatalf("attach diagnostic: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "quit"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := engine.Wait(); err != nil {
		t.Fatalf("host did not resume after rejected attach: %v", err)
	}
}

func TestGoHostCommand(t *testing.T) {
	helper := buildGoHost(t)
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage: spxgodebug <engine-pid>"},
		{[]string{"0"}, 2, "invalid SPX engine PID"},
		{[]string{"main"}, 2, "invalid SPX engine PID"},
		{[]string{"2147483648"}, 2, "invalid SPX engine PID"},
		// Both kernels reserve PIDs well below the largest signed 32-bit value.
		{[]string{"2147483647"}, 1, "spxgodebug:"},
		{[]string{"--supervise"}, 2, "supervis"},
	} {
		cmd := exec.CommandContext(t.Context(), helper, tc.args...)
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || !strings.Contains(string(out), tc.want) {
			t.Errorf("spxgodebug %v: %v, %q", tc.args, err, out)
		}
	}
}

// The native CI runners permit debugger attachment. Sandboxed unit-test
// environments can still check the loader's path and address independently.
func TestHostGoDAP(t *testing.T) {
	if os.Getenv("SPX_TEST_GO_HOST") != "1" {
		t.Skip("set SPX_TEST_GO_HOST=1 to exercise native debugger attachment")
	}
	helper := buildGoHost(t)
	driver := filepath.Join(hostTestDir, "host_dap.py")
	cmd := exec.CommandContext(t.Context(), "python3", driver, helper)
	runTestCommand(t, cmd)
}
