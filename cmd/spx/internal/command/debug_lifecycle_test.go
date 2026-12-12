// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin || windows

package command

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

const lifecycleVersion = "test-debug-lifecycle"

// Control actions and acknowledgments for the debugbridge test game.
const (
	releaseGame         = 'G'
	exitWith23          = 'F'
	resetAndFail        = 'R'
	resetAndExit        = 'Z'
	loseBridge          = 'L'
	malformedOnExit     = 'M'
	writeOutput         = 'O'
	holdOutputAndExit   = 'P'
	holdOutputAndFail   = 'Q'
	sendSIGTERM         = 'T'
	interruptTerminal   = 'I'
	detachedBeforeHello = 'E'
	resumedAfterDetach  = 'R'
)

func TestTerminalDebugLifecycle(t *testing.T) {
	t.Run("cancel after wait", func(t *testing.T) {
		engine := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")
		if err := startEngineProcess(engine); err != nil {
			t.Fatal(err)
		}
		if err := engine.Wait(); err != nil {
			t.Fatal(err)
		}
		if err := engine.Cancel(); !errors.Is(err, os.ErrProcessDone) {
			t.Fatalf("canceling a reaped engine: got %v, want %v", err, os.ErrProcessDone)
		}
	})

	bin := t.TempDir()
	names, err := launchpack.RuntimeNamesFor(lifecycleVersion, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{names.Bridge, names.Pack} {
		writeCommandTestFile(t, filepath.Join(bin, name), "fixture")
	}
	build := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"+executableSuffix(runtime.GOOS)), "build", "-o", filepath.Join(bin, names.Engine), "./testdata/debugbridge.go")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build game fixture: %v\n%s", err, out)
	}

	testGameExits(t, bin)
	t.Run("engine exits before bridge hello", func(t *testing.T) {
		game := startLifecycleGame(t, bin, "attach", nil, false)
		game.command(exitWith23)
		output := game.ReadSuccess().(*dap.OutputEvent).Body
		if output.Category != "stderr" || !strings.Contains(output.Output, "engine exited before connecting the script debugger") {
			t.Fatalf("missing bridge startup diagnostic: %+v", output)
		}
		game.ExpectExit(23)
		game.Disconnect(nil)
		game.expectTerminalExit(23)
	})

	t.Run("detach after bridge EOF", func(t *testing.T) {
		game := startLifecycleGame(t, bin, "attach", nil, true)
		game.Continue(1)
		game.command(loseBridge)
		// The probe resumed, then received EOF back from the adapter.
		var ack [2]byte
		if _, err := io.ReadFull(game.control, ack[:]); err != nil || ack != [2]byte{resumedAfterDetach, loseBridge} {
			t.Fatalf("bridge shutdown: %q, %v", ack, err)
		}
		game.Disconnect(nil)
		if _, err := game.ReadByte(); !errors.Is(err, io.EOF) {
			t.Fatalf("editor output after detach: %v", err)
		}
		game.command(exitWith23)
		game.expectTerminalExit(23)
	})

	t.Run("run without debugging", func(t *testing.T) { testRunWithoutDebugging(t, bin) })
	testEditorDisconnects(t, bin)
	t.Run("overlapping games use independent bridges", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Chdir(t.TempDir())
			t.Setenv("TMPDIR", "./.")
		}
		game := startLifecycleGame(t, bin, "attach", nil, true)
		game.Disconnect(nil)
		game.expectDetached(resumedAfterDetach)
		game.testOverlappingGame(names.Bridge)
		game.command(releaseGame)
		game.expectTerminalExit(0)
	})
}

func testGameExits(t *testing.T, bin string) {
	t.Helper()
	// These games exit while the editor is still connected.
	for _, tc := range []struct {
		name, request         string
		gameCommand           byte
		dapCode, terminalCode int
	}{
		{"attach exit", "attach", exitWith23, 23, 23},
		{"launch exit", "launch", exitWith23, 23, 0},
		{"reset then failure", "attach", resetAndFail, 23, 23},
		{"reset then success", "attach", resetAndExit, 0, 0},
		{"lost bridge", "launch", loseBridge, 1, 0},
		{"malformed event before exit", "attach", malformedOnExit, 1, 1},
		{"engine output", "launch", writeOutput, 0, 0},
		{"inherited output after success", "attach", holdOutputAndExit, 0, 0},
		{"inherited output after failure", "attach", holdOutputAndFail, 23, 23},
		{"direct SIGTERM", "attach", sendSIGTERM, 143, 143},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.gameCommand == sendSIGTERM && runtime.GOOS == "windows" {
				t.Skip("POSIX signal exit status")
			}
			game := startLifecycleGame(t, bin, tc.request, nil, true)
			game.Continue(1)
			if tc.gameCommand == sendSIGTERM {
				engine, err := os.FindProcess(game.pid)
				if err != nil {
					t.Fatal(err)
				}
				defer engine.Release()
				if err := engine.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			} else {
				game.command(tc.gameCommand)
			}
			if tc.gameCommand == holdOutputAndExit || tc.gameCommand == holdOutputAndFail {
				holder, err := game.games.Accept()
				if err != nil {
					t.Fatal(err)
				}
				defer holder.Close()
			}
			output := make(map[string]string)
			msg := game.ReadSuccess()
			for {
				event, ok := msg.(*dap.OutputEvent)
				if !ok {
					break
				}
				output[event.Body.Category] += event.Body.Output
				msg = game.ReadSuccess()
			}
			if code := msg.(*dap.ExitedEvent).Body.ExitCode; code != tc.dapCode {
				t.Fatalf("DAP exit code = %d, want %d (output %q)", code, tc.dapCode, output)
			}
			_ = game.ReadSuccess().(*dap.TerminatedEvent)
			lostBridge := strings.Contains(output["stderr"], "lost connection to the script debugger")
			if lostBridge != (tc.gameCommand == loseBridge) {
				t.Fatalf("unexpected bridge diagnostic: %q", output)
			}
			if tc.gameCommand == malformedOnExit && !strings.Contains(output["stderr"], "unexpected script debugger event") {
				t.Fatalf("missing final bridge diagnostic: %q", output)
			}
			if tc.gameCommand == writeOutput && (output["stdout"] != "game stdout\uFFFD" || output["stderr"] != "game stderr") {
				t.Fatalf("engine output categories: %q", output)
			}
			game.Disconnect(nil)
			game.expectTerminalExit(tc.terminalCode)
		})
	}
}

func testRunWithoutDebugging(t *testing.T, bin string) {
	t.Helper()
	// Nested invocations can inherit a different game's debugger environment.
	t.Setenv(spxdebug.AddrEnv, "127.0.0.1:1")
	t.Setenv(spxdebug.TokenEnv, "outer-game")
	g := startLifecycleGame(t, bin, "launch", map[string]bool{"noDebug": true}, false)
	restart := func(args any) {
		t.Helper()
		g.Send("restart", args)
		_ = g.ReadSuccess().(*dap.RestartResponse)
		g.readProcess()
	}

	g.expectPlainOutput()
	g.command(exitWith23)
	_ = g.ReadSuccess().(*dap.OutputEvent) // The exit-status diagnostic.
	g.ExpectExit(23)
	restart(nil) // Inherit noDebug.
	g.expectPlainOutput()

	// Cancel the live plain game and explicitly re-enable debugging.
	dir := g.dir
	restart(map[string]any{"arguments": map[string]bool{"noDebug": false}})
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restarted before the old game was cleaned up: %s (%v)", dir, err)
	}
	g.command(releaseGame)
	_ = g.ReadSuccess().(*dap.StoppedEvent)
	g.Disconnect(nil)
	g.expectTerminalExit(0)
}

func (g *lifecycleGame) expectPlainOutput() {
	g.t.Helper()
	g.command(releaseGame)
	text := make(map[string]string)
	for !strings.Contains(text["stdout"], "\n") || !strings.Contains(text["stderr"], "\n") {
		msg := g.ReadSuccess()
		output, ok := msg.(*dap.OutputEvent)
		if !ok {
			g.t.Fatalf("run without debugging produced %T while waiting for engine output", msg)
		}
		text[output.Body.Category] += output.Body.Output
	}
	if text["stdout"] != fmt.Sprintln(g.pid) || text["stderr"] != "plain game\n" {
		g.t.Fatalf("plain engine PID %d, output %q", g.pid, text)
	}
}

func testEditorDisconnects(t *testing.T, bin string) {
	t.Helper()
	killedCode := 137 // os/exec kills a canceled child with SIGKILL.
	if runtime.GOOS == "windows" {
		killedCode = 1 // os.Process.Kill uses TerminateProcess with exit code 1.
	}
	// The editor leaves first. A nonzero marker means the game must survive
	// and acknowledge the detach over its independent control connection.
	for _, tc := range []struct {
		name, request, action string
		args                  map[string]bool
		marker, finish        byte
		terminalCode          int
	}{
		{"disconnect", "attach", "disconnect", nil, resumedAfterDetach, releaseGame, 0},
		{"editor EOF", "attach", "EOF", nil, resumedAfterDetach, releaseGame, 0},
		{"before hello", "attach", "disconnect", nil, detachedBeforeHello, releaseGame, 0},
		{"terminal interrupt", "attach", "disconnect", nil, resumedAfterDetach, interruptTerminal, killedCode},
		{"terminateDebuggee", "attach", "disconnect", map[string]bool{"terminateDebuggee": true}, 0, 0, 0},
		{"terminate", "attach", "terminate", nil, 0, 0, 0},
		{"launch", "launch", "disconnect", nil, 0, 0, 0},
		{"launch detach", "launch", "disconnect", map[string]bool{"terminateDebuggee": false}, resumedAfterDetach, releaseGame, 0},
		{"detach then exit", "attach", "disconnect", nil, resumedAfterDetach, exitWith23, 23},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := startLifecycleGame(t, bin, tc.request, nil, tc.marker != detachedBeforeHello)
			switch tc.action {
			case "EOF":
				game.editor.Close()
			case "terminate":
				game.Send("terminate", nil)
				_ = game.ReadSuccess().(*dap.TerminateResponse)
				for {
					if _, ended := game.ReadSuccess().(*dap.TerminatedEvent); ended {
						break
					}
				}
				game.Disconnect(nil)
			case "disconnect":
				game.Disconnect(tc.args)
			}
			if tc.marker != 0 {
				game.expectDetached(tc.marker)
				if tc.finish == interruptTerminal {
					game.interrupt()
				} else {
					game.command(tc.finish)
				}
			}
			game.expectTerminalExit(tc.terminalCode)
		})
	}
}

type lifecycleGame struct {
	*debugtest.DAPClient
	t         *testing.T
	editor    net.Conn
	cmd       *CmdTool
	games     *net.TCPListener
	control   net.Conn
	pid       int
	dir       string
	interrupt context.CancelFunc
	done      chan error
}

func startLifecycleGame(t *testing.T, bin, request string, args any, pause bool) *lifecycleGame {
	t.Helper()
	games, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { games.Close() })
	deadline := time.Now().Add(10 * time.Second)
	games.SetDeadline(deadline)
	t.Setenv("SPX_TEST_GAME_CONTROL", games.Addr().String())
	root := t.TempDir()
	mustWriteAssetIndex(t, root)
	cmd := &CmdTool{GoBinPath: bin, TargetDir: root, Version: lifecycleVersion, Args: ExtraArgs{ScriptDebug: request == "attach"}}
	// Stdio launch and terminal attach must both close editor output while
	// the detached session is still waiting for the game.
	in, editorWrite := net.Pipe()
	out, editorRead := net.Pipe()
	t.Cleanup(func() { editorWrite.Close(); editorRead.Close() })
	editorWrite.SetDeadline(deadline)
	editorRead.SetDeadline(deadline)
	ctx, interrupt := context.WithDeadline(t.Context(), deadline)
	t.Cleanup(interrupt)
	g := &lifecycleGame{
		DAPClient: debugtest.NewDAPClient(t, editorWrite, editorRead),
		t:         t, editor: editorWrite, cmd: cmd, games: games,
		interrupt: interrupt, done: make(chan error, 1),
	}
	go func() { g.done <- adapter.Serve(ctx, in, out, root, &debugSession{cmd: cmd}) }()
	g.Send("initialize", dap.InitializeRequestArguments{AdapterID: "spx", LinesStartAt1: true})
	caps := g.ReadSuccess().(*dap.InitializeResponse).Body
	if !caps.SupportsTerminateRequest || !caps.SupportTerminateDebuggee {
		t.Fatal("missing termination capabilities")
	}
	g.Send(request, args)
	_ = g.ReadSuccess().(*dap.InitializedEvent)
	g.Send("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: filepath.Join(root, "Calf.spx")}, Lines: []int{2}})
	_ = g.ReadSuccess().(*dap.SetBreakpointsResponse)
	g.Send("configurationDone", nil)
	_ = g.ReadSuccess().(*dap.ConfigurationDoneResponse)
	response := g.ReadSuccess().(dap.ResponseMessage).GetResponse()
	if response.Command != request {
		t.Fatalf("got response to %q, want %q", response.Command, request)
	}
	g.readProcess()
	if pause {
		g.command(releaseGame)
		_ = g.ReadSuccess().(*dap.StoppedEvent)
	}
	return g
}

func (g *lifecycleGame) readProcess() {
	g.t.Helper()
	g.pid = g.ReadSuccess().(*dap.ProcessEvent).Body.SystemProcessId
	control, err := g.games.Accept()
	if err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { control.Close() })
	g.control = control
	control.SetDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewDecoder(control).Decode(&g.dir); err != nil {
		g.t.Fatal(err)
	}
}

func (g *lifecycleGame) command(c byte) {
	g.t.Helper()
	if _, err := g.control.Write([]byte{c}); err != nil {
		g.t.Fatal(err)
	}
}

func (g *lifecycleGame) expectDetached(want byte) {
	g.t.Helper()
	if _, err := g.ReadByte(); !errors.Is(err, io.EOF) {
		g.t.Fatalf("editor output did not close on detach: %v", err)
	}
	if want == detachedBeforeHello {
		g.command(releaseGame) // Let a game that has not sent hello discover the detach.
	}
	var marker [1]byte
	if _, err := io.ReadFull(g.control, marker[:]); err != nil || marker[0] != want {
		g.t.Fatalf("game failed to resume after detach: %q, %v", marker, err)
	}
	select {
	case err := <-g.done:
		g.t.Fatalf("terminal returned before game finished: %v", err)
	default:
	}
}

func (g *lifecycleGame) expectTerminalExit(want int) {
	g.t.Helper()
	select {
	case err := <-g.done:
		if code := adapter.ExitCode(err); code != want {
			g.t.Fatalf("terminal exit code = %d (%v), want %d", code, err, want)
		}
	case <-time.After(5 * time.Second):
		g.t.Fatal("terminal did not reap game")
	}
	if _, err := os.Stat(g.dir); !errors.Is(err, os.ErrNotExist) {
		g.t.Fatalf("game session still present after exit: %s (%v)", g.dir, err)
	}
}

// While the first detached game is still running, update the installed bridge
// and launch a second instance of the same project. Let it exit first.
func (g *lifecycleGame) testOverlappingGame(bridge string) {
	t := g.t
	t.Helper()
	first := filepath.Join(g.dir, "lib", bridge)
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a newly installed bridge with different symbols.
	installed := filepath.Join(g.cmd.GoBinPath, bridge)
	writeCommandTestFile(t, installed, "new bridge")
	defer writeCommandTestFile(t, installed, "fixture")
	editor, detach := context.WithCancel(t.Context())
	detach()
	done := make(chan error, 1)
	go func() {
		done <- (&debugSession{cmd: g.cmd}).Run(t.Context(), editor, adapter.RunConfig{Mode: "attach", Headless: true}, quietGameEvents{})
	}()
	game, err := g.games.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	game.SetDeadline(time.Now().Add(5 * time.Second))
	var secondDir string
	if err := json.NewDecoder(game).Decode(&secondDir); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(secondDir, "lib", bridge)
	other, err := os.Stat(second)
	if err != nil || os.SameFile(info, other) || g.dir == secondDir {
		t.Fatalf("games share a bridge: %s, %s (%v)", first, second, err)
	}
	if data := readTestFile(t, second); data != "new bridge" {
		t.Fatalf("second bridge = %q", data)
	}
	// Exporting this project clears its shared runtime staging directory.
	if err := g.cmd.Clear(); err != nil {
		t.Fatal(err)
	}
	if current, err := os.Stat(second); err != nil || !os.SameFile(other, current) {
		t.Fatalf("export removed the second game's bridge: %s (%v)", second, err)
	}
	if _, err := game.Write([]byte("GG")); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(secondDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second game session still present after exit: %s (%v)", secondDir, err)
	}
	if current, err := os.Stat(first); err != nil || !os.SameFile(info, current) {
		t.Fatalf("first game lost its loaded bridge: %s (%v)", first, err)
	}
	if data := readTestFile(t, first); data != "fixture" {
		t.Fatalf("first bridge changed to %q", data)
	}
}

type quietGameEvents struct{}

func (quietGameEvents) Loaded(map[string][]int)            {}
func (quietGameEvents) Stopped(spxdebug.Stop)              {}
func (quietGameEvents) Output(string, string)              {}
func (quietGameEvents) ProcessStarted(string, int, string) {}

func TestDebugGameStartupErrors(t *testing.T) {
	project := t.TempDir()
	s := debugSession{cmd: &CmdTool{GoBinPath: t.TempDir(), Version: "test-missing"}}
	for _, tc := range []struct{ mode, path, want string }{
		{"attach", project, "use a launch request"},
		{"launch", filepath.Join(project, "missing"), "resolve target directory"},
		{"launch", project, "runtime assets not available"},
	} {
		if err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: tc.mode, Project: tc.path, Headless: true}, quietGameEvents{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("start project %q = %v, want %q", tc.path, err, tc.want)
		}
	}
	names, err := launchpack.RuntimeNamesFor(s.cmd.Version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{names.Engine, names.Pack, names.Bridge} {
		if err := os.WriteFile(filepath.Join(s.cmd.GoBinPath, name), []byte("invalid executable"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: "launch", Project: project, Headless: true}, quietGameEvents{}); err == nil || !strings.Contains(err.Error(), "AssetDir") {
		t.Fatalf("start without assets = %v", err)
	}
	if runtime.GOOS != "windows" {
		t.Run("missing temporary directory", func(t *testing.T) {
			alias := filepath.Join(t.TempDir(), "tmp")
			if err := os.Symlink(project, alias); err != nil {
				t.Fatal(err)
			}
			missing := filepath.Join(alias, "missing-tmpdir")
			for _, dir := range []string{missing, missing + "/.."} {
				t.Setenv("TMPDIR", dir)
				err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: "launch", Project: project, Headless: true}, quietGameEvents{})
				var pathErr *os.PathError
				if !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != dir {
					t.Errorf("missing TMPDIR %q: %v", dir, err)
				}
			}
		})
	}
	mustWriteAssetIndex(t, project)
	for _, noDebug := range []bool{false, true} {
		config := adapter.RunConfig{Mode: "launch", Project: project, Headless: true, NoDebug: noDebug}
		err := s.Run(t.Context(), t.Context(), config, quietGameEvents{})
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || filepath.Base(pathErr.Path) != names.Engine {
			t.Fatalf("invalid engine with noDebug=%t: got %v, want an error starting %s", noDebug, err, names.Engine)
		}
	}
}

func TestDebugSignalContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("cannot send a POSIX SIGTERM to the test process")
	}
	// Keep a missing subscription from terminating the test runner.
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, syscall.SIGTERM)
	defer signal.Stop(guard)
	ctx, stop := debugSignalContext()
	defer stop()
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer process.Release()
	if err := process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the adapter did not cancel its engine context on SIGTERM")
	}
}

func TestDebugStdio(t *testing.T) {
	in, requests, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer requests.Close()
	responses, out, err := os.Pipe()
	if err != nil {
		in.Close()
		t.Fatal(err)
	}
	defer responses.Close()

	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	client := debugtest.NewDAPClient(t, requests, responses)
	seq := client.Send("disconnect", nil)
	if err := (&CmdTool{Args: ExtraArgs{Path: t.TempDir()}}).runDebugAdapter(); err != nil {
		t.Fatal(err)
	}
	if res := client.ReadSuccess().(*dap.DisconnectResponse); res.RequestSeq != seq {
		t.Fatalf("disconnect reply = %+v", res)
	}
}

func TestDebugAttach(t *testing.T) {
	occupied, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	cmd := CmdTool{Args: ExtraArgs{ScriptDebug: true, DebugPort: occupied.Addr().(*net.TCPAddr).Port}}
	if err := cmd.runDebugAdapter(); err == nil {
		t.Fatal("opened a second listener on the occupied debug port")
	}
	cmd.Args.DebugPort = 0
	t.Run("cannot write pairing code", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		reader, status := io.Pipe()
		reader.Close()
		defer status.Close()
		if err := cmd.serveDebugAttach(ctx, status); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("pairing code write failure: %v", err)
		}
	})
	for _, tc := range []struct {
		name             string
		openEditor, pair bool
	}{
		{"pair and disconnect", true, true},
		{"cancel listener", false, false},
		{"cancel during pairing", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			r, w := io.Pipe()
			defer r.Close()
			defer w.Close()
			done := make(chan error, 1)
			go func() {
				err := cmd.serveDebugAttach(ctx, w)
				w.CloseWithError(err)
				done <- err
			}()
			addr, token := readPairingCode(t, r)
			if tc.openEditor {
				_ = dialTestEditor(t, addr) // An initialized editor without a credential still has no claim.
			}
			if !tc.pair {
				cancel()
				if err := <-done; !errors.Is(err, net.ErrClosed) {
					t.Fatalf("canceled attach = %v", err)
				}
				return
			}
			for _, req := range []struct {
				command string
				args    any
				want    string
			}{
				{"setBreakpoints", nil, "pairing code"},
				{"attach", nil, "pairing code"},
				{"attach", map[string]string{"pairingToken": "wrong"}, "pairing code"},
				{"attach", map[string]string{"pairingToken": token, "headless": "true"}, "headless"},
			} {
				client := dialTestEditor(t, addr)
				client.Send(req.command, req.args)
				if res := client.ReadMessage().(dap.ResponseMessage).GetResponse(); res.Success || !strings.Contains(strings.ToLower(res.Message), req.want) {
					t.Fatalf("pairing rejection = %+v", res)
				}
			}
			client := dialTestEditor(t, addr)
			client.Send("attach", map[string]string{"pairingToken": token})
			_ = client.ReadSuccess().(*dap.InitializedEvent)
			if other, err := net.DialTimeout("tcp4", addr, time.Second); err == nil {
				other.Close()
				t.Fatal("paired listener accepted another editor")
			}
			seq := client.Send("disconnect", nil)
			_ = client.ReadMessage().(*dap.ErrorResponse) // The pending attach never started its game.
			if res := client.ReadSuccess().(*dap.DisconnectResponse); res.RequestSeq != seq {
				t.Fatalf("disconnect reply = %+v", res)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func readPairingCode(t *testing.T, r io.Reader) (string, string) {
	t.Helper()
	status := bufio.NewReader(r)
	line, err := status.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var addr string
	if _, err := fmt.Sscanf(line, "Waiting for an SPX debugger at %s", &addr); err != nil {
		t.Fatal(line, err)
	}
	code, err := status.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	port, token, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(code), "Pairing code: "), "/")
	if !ok || token == "" || addr != net.JoinHostPort("127.0.0.1", port) {
		t.Fatal("missing pairing code for the listening port")
	}
	return addr, token
}

func dialTestEditor(t *testing.T, addr string) *debugtest.DAPClient {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	client := debugtest.NewDAPClient(t, conn, conn)
	client.Send("initialize", nil)
	_ = client.ReadSuccess().(*dap.InitializeResponse)
	return client
}
