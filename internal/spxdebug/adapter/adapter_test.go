// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

type testBackend struct {
	pid        int
	file       string
	commands   chan string
	updates    chan []int
	launch     chan RunConfig
	finish     chan error
	failResume error
}

func (b *testBackend) Run(ctx, editor context.Context, config RunConfig, events Events) error {
	b.launch <- config
	b.pid++
	events.ProcessStarted("test-engine", b.pid, "")
	events.Loaded(map[string][]int{b.file: {5}})
	events.Stopped(spxdebug.Stop{Reason: "breakpoint", Frames: []spxdebug.Frame{{Source: b.file, Line: 5, Function: "Calf.Main", Variables: []spxdebug.Variable{{Name: "data", Value: "7", Type: "int"}}}}})
	for {
		select {
		case action := <-b.commands:
			if action == spxdebug.Pause {
				events.Stopped(spxdebug.Stop{Reason: "pause", Frames: []spxdebug.Frame{{Source: b.file, Line: 5, Function: "Calf.Main"}}})
				continue
			}
			events.Output("stdout", action+"\n")
			if action != "continue" {
				events.Stopped(spxdebug.Stop{Reason: "step", Frames: []spxdebug.Frame{{Source: b.file, Line: 5, Function: "Calf.Main"}}})
			}
		case err := <-b.finish:
			return err
		case <-ctx.Done():
			// Simulate buffered output and a stop racing with restart.
			events.Output("stderr", "from old engine\n")
			events.Stopped(spxdebug.Stop{Reason: "step", Frames: []spxdebug.Frame{{Source: b.file, Line: 99, Function: "old engine"}}})
			return ctx.Err()
		}
	}
}

func (b *testBackend) SetBreakpoints(path string, lines []int) {
	if path == b.file {
		b.updates <- slices.Clone(lines)
	}
}

func (b *testBackend) Pause() error {
	b.commands <- spxdebug.Pause
	return nil
}

func (b *testBackend) Resume(action string) error {
	if b.failResume != nil {
		return b.failResume
	}
	b.commands <- action
	return nil
}

func TestRequestsBeforeLaunch(t *testing.T) {
	requests := []struct {
		command string
		args    any
		reject  string
	}{
		{"launch", nil, "initialized"},
		{"initialize", map[string]string{"pathFormat": "uri"}, "native file paths"},
		{"initialize", map[string]string{"adapterID": "spx"}, ""},
		{"initialize", nil, "already initialized"},
		{"launch", map[string]string{"headless": "invalid"}, "cannot unmarshal"},
		{"setBreakpoints", nil, "launched or attached project"},
		{"configurationDone", nil, "awaiting configuration"},
		{"terminate", nil, "No active script"},
		{"pause", dap.PauseArguments{ThreadId: 1}, "No active script"},
		{"restart", nil, "No active script"},
		{"evaluate", nil, "No suspended script"},
		{"stackTrace", nil, ""},
		{"clientExtension", nil, "Unsupported request: clientExtension"},
		{"setExceptionBreakpoints", nil, ""},
	}
	var in, out bytes.Buffer
	// Clients can echo an event. Only requests should get a response.
	if err := dap.WriteBaseMessage(&in, []byte(`{"type":"event","seq":1,"event":"initialized"}`)); err != nil {
		t.Fatal(err)
	}
	client := debugtest.NewDAPClient(t, &in, &out)
	for _, q := range requests {
		client.Send(q.command, q.args)
	}
	if err := Serve(t.Context(), &in, &out, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	for i, q := range requests {
		msg := client.ReadMessage()
		response := msg.(dap.ResponseMessage).GetResponse()
		if response.RequestSeq != i+1 || response.Command != q.command || response.Success != (q.reject == "") || !strings.Contains(response.Message, q.reject) {
			t.Errorf("%s: unexpected response %+v", q.command, response)
		}
	}
	if _, err := dap.ReadProtocolMessage(client.Reader); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected trailing response: %v", err)
	}
}

func TestTransportErrorsReachCaller(t *testing.T) {
	root := t.TempDir()
	truncated := strings.NewReader("Content-Length: 10\r\n\r\n{}")
	if err := Serve(t.Context(), truncated, io.Discard, root, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated request: %v", err)
	}

	var input bytes.Buffer
	r, out := io.Pipe()
	r.Close()
	debugtest.NewDAPClient(t, &input, r).Send("initialize", nil)
	if err := Serve(t.Context(), &input, out, root, nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("closed editor output: %v", err)
	}
}

func TestDefaultProjectAfterWorkingDirectoryRemoved(t *testing.T) {
	project := t.TempDir()
	work := t.TempDir()
	t.Chdir(work)
	if err := os.Remove(work); err != nil {
		t.Skipf("cannot remove the active working directory: %v", err)
	}
	if _, err := os.Getwd(); err == nil {
		t.Skip("system can still resolve the removed working directory")
	}
	if err := Serve(t.Context(), strings.NewReader(""), io.Discard, ".", nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("relative project: got %v, want missing working directory", err)
	}
	if err := Serve(t.Context(), strings.NewReader(""), io.Discard, project, nil); err != nil {
		t.Fatalf("absolute project: %v", err)
	}
}

// An editor can half-close its input and leave an unread response on stdout.
func TestHalfClosedDAPInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var in bytes.Buffer
		debugtest.NewDAPClient(t, &in, nil).Send("initialize", nil)
		reader, writer := io.Pipe()
		defer reader.Close()
		// Like inherited stdout, the session cannot interrupt this writer.
		out := struct{ io.Writer }{writer}
		defer writer.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 3*disconnectGrace)
		defer cancel()
		if err := Serve(ctx, &in, out, ".", nil); err != nil || ctx.Err() != nil {
			t.Fatalf("blocked after EOF: %v (parent context: %v)", err, ctx.Err())
		}
	})
}

func TestCanceledSessionReleasesOpenTransport(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	in, peer := io.Pipe()
	defer peer.Close()
	if err := Serve(ctx, in, io.Discard, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled session: %v", err)
	}
}

func TestEditorDisconnectDuringLaunch(t *testing.T) {
	var input bytes.Buffer
	editor, out := io.Pipe()
	defer editor.Close()
	client := debugtest.NewDAPClient(t, &input, editor)
	for _, cmd := range []string{"initialize", "launch", "configurationDone"} {
		client.Send(cmd, nil)
	}
	b := &testBackend{launch: make(chan RunConfig, 1)}
	root := t.TempDir()
	done := make(chan error, 1)
	go func() { done <- Serve(t.Context(), &input, out, root, b) }()
	_ = client.ReadSuccess().(*dap.InitializeResponse)
	_ = client.ReadSuccess().(*dap.InitializedEvent)
	editor.Close() // The client never receives the launch acknowledgment.
	if err := <-done; !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("disconnect during launch: %v", err)
	}
	if len(b.launch) != 0 {
		t.Fatal("started a game after losing the editor")
	}
}

func TestDefaultProjectThroughDirectoryLink(t *testing.T) {
	root := realDir(t.TempDir())
	nested := filepath.Join(root, "game", "nested")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	symlink(t, nested, filepath.Join(root, "link"))
	t.Chdir(root)
	project := filepath.FromSlash("link/..")
	var input, output bytes.Buffer
	client := debugtest.NewDAPClient(t, &input, &output)
	for _, command := range []string{"initialize", "launch", "configurationDone", "disconnect"} {
		client.Send(command, nil)
	}
	b := &testBackend{launch: make(chan RunConfig, 1)}
	if err := Serve(t.Context(), &input, &output, project, b); err != nil {
		t.Fatal(err)
	}
	select {
	case config := <-b.launch:
		if config.Project != filepath.Dir(nested) {
			t.Errorf("launched project %q, want %q", config.Project, filepath.Dir(nested))
		}
	default:
		t.Fatal("game did not launch")
	}
}

func TestTerminateWithoutFinalDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var requests, output bytes.Buffer
		client := debugtest.NewDAPClient(t, &requests, &output)
		for _, cmd := range []string{"initialize", "attach", "configurationDone", "terminate"} {
			client.Send(cmd, nil)
		}
		in, editor := io.Pipe()
		defer editor.Close()
		go io.Copy(editor, &requests) // Keep stdin open after the terminate request.
		b := &testBackend{file: filepath.Join(t.TempDir(), "Game.spx"), launch: make(chan RunConfig, 1)}
		if err := Serve(t.Context(), in, &output, filepath.Dir(b.file), b); err != nil {
			t.Fatal(err)
		}
		var acknowledged, exited, terminated bool
		for client.Buffered() > 0 || output.Len() > 0 {
			msg := client.ReadMessage()
			switch v := msg.(type) {
			case *dap.TerminateResponse:
				acknowledged = v.Success
			case *dap.ExitedEvent:
				exited = acknowledged
			case *dap.TerminatedEvent:
				terminated = exited
			}
		}
		if !terminated {
			t.Fatal("expected a successful terminate response followed by exited and terminated")
		}
	})
}

func TestPairingRequiresInitialize(t *testing.T) {
	for _, tc := range []struct {
		name, command, want string
		args                any
	}{
		{"disconnected before initialize", "", "EOF", nil},
		{"attach before initialize", "attach", "expected initialize", map[string]string{"pairingToken": "test-code"}},
		{"unsupported path format", "initialize", "could not initialize", map[string]string{"pathFormat": "uri"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in bytes.Buffer
			if tc.command != "" {
				debugtest.NewDAPClient(t, &in, nil).Send(tc.command, tc.args)
			}
			err := serve(t.Context(), &in, io.Discard, t.TempDir(), nil, func(string) bool {
				t.Fatal("claimed a session before initialization")
				return false
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("pairing returned %v, want %q", err, tc.want)
			}
		})
	}
}

func TestFullPairingListener(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	root := t.TempDir()
	done := make(chan error, 1)
	go func() { done <- ServePaired(t.Context(), ln, "test-code", root, nil) }()
	dial := func() net.Conn {
		t.Helper()
		c, err := net.DialTimeout("tcp4", ln.Addr().String(), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// Each initialize reply confirms the editor owns a handshake slot.
	// The ninth connection closes while those eight can still pair.
	var waiting []*debugtest.DAPClient
	for range 8 {
		c := dial()
		peer := debugtest.NewDAPClient(t, c, c)
		peer.Send("initialize", nil)
		_ = peer.ReadSuccess().(*dap.InitializeResponse)
		waiting = append(waiting, peer)
	}
	if _, err := dial().Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("extra connection read: got %v, want EOF", err)
	}
	winner := waiting[0]
	winner.Send("attach", map[string]string{"pairingToken": "test-code"})
	_ = winner.ReadSuccess().(*dap.InitializedEvent)
	for _, peer := range waiting[1:] {
		if _, err := peer.ReadByte(); err != io.EOF {
			t.Fatalf("pending editor after pairing: got %v, want EOF", err)
		}
	}
	winner.Send("disconnect", nil)
	_ = winner.ReadMessage().(*dap.ErrorResponse) // attach was awaiting configuration
	_ = winner.ReadSuccess().(*dap.DisconnectResponse)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

type sessionCase struct {
	name, mode, initialize string
	line, column           int // client coordinates of the stop at script line 5
	paired                 bool
	failBeforeRestart      bool
	exitErr                error
}

func TestDebugSession(t *testing.T) {
	const defaults = `{"adapterID":"spx"}`
	const zeroBased = `{"adapterID":"spx","linesStartAt1":false,"columnsStartAt1":false}`
	for _, tt := range []sessionCase{
		{name: "launch", mode: "launch", initialize: defaults, line: 5, column: 1},
		{name: "attach", mode: "attach", initialize: zeroBased, line: 4},
		{name: "paired coordinate defaults", mode: "attach", initialize: defaults, line: 5, column: 1, paired: true},
		{name: "paired zero-based coordinates", mode: "attach", initialize: zeroBased, line: 4, paired: true},
		{name: "restart after natural failure", mode: "attach", initialize: `{"adapterID":"spx","linesStartAt1":false}`,
			line: 4, column: 1, failBeforeRestart: true},
		{name: "replacement engine fails", mode: "launch", initialize: `{"adapterID":"spx","linesStartAt1":true,"columnsStartAt1":false}`,
			line: 5, exitErr: errors.New("engine failed")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mode := tt.mode
			root := realDir(t.TempDir())
			project := root
			if mode == "launch" {
				project = filepath.Join(root, "demo")
			}
			b := &testBackend{
				file: filepath.Join(project, "Calf.spx"), commands: make(chan string, 1),
				updates: make(chan []int, 4), launch: make(chan RunConfig, 1), finish: make(chan error, 1),
			}
			server, client := net.Pipe()
			defer client.Close()
			if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			args := map[string]any{"projectDir": "demo", "headless": true}
			var claim func(string) bool
			if tt.paired {
				args["pairingToken"] = "test-code"
				claim = func(token string) bool { return token == "test-code" }
			}
			go func() { done <- serve(t.Context(), server, server, root, b, claim) }()
			driver := debugtest.NewDAPClient(t, client, client)

			bp := b.configure(t, driver, tt, args)
			want := RunConfig{Mode: mode, Project: project, Headless: true}
			b.expectStart(t, driver, mode, 1, want, bp)
			thread := inspectAndStep(t, driver, b.file, tt.line, tt.column)

			send, read := driver.Send, driver.ReadSuccess
			var restart any
			if mode == "attach" {
				// Restart a running or naturally exited game.
				driver.Continue(thread)
				_ = read().(*dap.OutputEvent)
				if tt.failBeforeRestart {
					b.finish <- errors.New("old engine failed")
					_ = read().(*dap.OutputEvent)
					driver.ExpectExit(1)
				}
				restart = map[string]any{"arguments": map[string]any{"headless": false, "projectDir": "another-project", "request": "launch"}}
				want.Headless = false
			} else {
				// Invalid restarts must leave the launch suspended at the last step.
				for _, args := range []any{"invalid", map[string]any{"arguments": map[string]any{"headless": "invalid"}}} {
					send("restart", args)
					res := driver.ReadMessage().(dap.ResponseMessage).GetResponse()
					if res.Command != "restart" || res.Success {
						t.Fatalf("invalid restart: %+v", res)
					}
				}
				if tt.exitErr != nil {
					// Both projects contain the original breakpoint.
					restart = map[string]any{"arguments": map[string]any{"projectDir": "."}}
					want.Project = root
				}
			}
			send("restart", restart)
			if pending := read().(*dap.BreakpointEvent).Body.Breakpoint; pending.Id != bp.Id || pending.Verified {
				t.Fatalf("breakpoint pending restart: %+v", pending)
			}

			b.expectStart(t, driver, "restart", 2, want, bp)
			send("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: b.file}, Breakpoints: []dap.SourceBreakpoint{}})
			if len(read().(*dap.SetBreakpointsResponse).Body.Breakpoints) != 0 || len(<-b.updates) != 0 {
				t.Fatal("breakpoints weren't cleared")
			}
			if mode == "launch" {
				driver.Continue(thread)
				if read().(*dap.OutputEvent).Body.Output != "continue\n" {
					t.Fatal("missing output")
				}
				b.finish <- tt.exitErr
				if tt.exitErr != nil {
					out := read().(*dap.OutputEvent).Body
					if out.Category != "stderr" || out.Output != tt.exitErr.Error()+"\n" {
						t.Fatalf("engine failure output: %+v", out)
					}
					driver.ExpectExit(1)
				} else {
					driver.ExpectExit(0)
				}
			}
			// Attach disconnects while suspended. On natural launch exit VS Code
			// sends this request after receiving the terminated event.
			driver.Disconnect(nil)
			if mode == "attach" {
				b.finish <- nil
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("session did not stop")
			}
		})
	}
}

func (b *testBackend) configure(t *testing.T, driver *debugtest.DAPClient, tt sessionCase, args map[string]any) dap.Breakpoint {
	t.Helper()
	send, read := driver.Send, driver.ReadSuccess
	send("initialize", json.RawMessage(tt.initialize))
	caps := read().(*dap.InitializeResponse).Body
	if !caps.SupportsConfigurationDoneRequest || !caps.SupportsRestartRequest {
		t.Fatal("missing configuration or restart capability")
	}
	send(tt.mode, args)
	_ = read().(*dap.InitializedEvent)
	point := func(path string, line int) dap.Breakpoint {
		t.Helper()
		send("setBreakpoints", dap.SetBreakpointsArguments{
			Source: dap.Source{Path: path}, Breakpoints: []dap.SourceBreakpoint{{Line: line}},
		})
		return read().(*dap.SetBreakpointsResponse).Body.Breakpoints[0]
	}
	bp := point("Calf.spx", tt.line)
	if bp.Verified || bp.Id < 1 || bp.Source.Path != b.file || bp.Line != tt.line {
		t.Fatalf("pending breakpoint: %+v", bp)
	}
	if got := <-b.updates; !slices.Equal(got, []int{5}) {
		t.Fatalf("initial breakpoints %v", got)
	}
	native := point("sprite_clone.go", 52)
	if native.Verified || native.Id != 0 || !strings.Contains(native.Message, "Go Host") {
		t.Fatalf("native breakpoint in script session: %+v", native)
	}
	send("configurationDone", nil)
	_ = read().(*dap.ConfigurationDoneResponse)
	return bp
}

// Both launch and restart must acknowledge the request, report a new process,
// verify the same breakpoint, then stop at it.
func (b *testBackend) expectStart(t *testing.T, driver *debugtest.DAPClient, command string, pid int, want RunConfig, bp dap.Breakpoint) {
	t.Helper()
	read := driver.ReadSuccess
	if res := read().(dap.ResponseMessage).GetResponse(); res.Command != command {
		t.Fatalf("expected %s acknowledgment, got %+v", command, res)
	}
	if got := read().(*dap.ProcessEvent).Body; got.SystemProcessId != pid || !got.IsLocalProcess || got.Name != "test-engine" || got.StartMethod != "launch" {
		t.Fatalf("engine process: %+v", got)
	}
	if got := read().(*dap.BreakpointEvent).Body.Breakpoint; !got.Verified || got.Id != bp.Id || got.Line != bp.Line {
		t.Fatalf("verified breakpoint: %+v", got)
	}
	if got := <-b.launch; got != want {
		t.Fatalf("engine config %+v, want %+v", got, want)
	}
	stop := read().(*dap.StoppedEvent).Body
	if stop.Reason != "breakpoint" || !slices.Equal(stop.HitBreakpointIds, []int{bp.Id}) {
		t.Fatalf("stopped: %+v", stop)
	}
}

func inspectAndStep(t *testing.T, driver *debugtest.DAPClient, file string, line, column int) int {
	t.Helper()
	send, read := driver.Send, driver.ReadSuccess
	send("threads", nil)
	thread := read().(*dap.ThreadsResponse).Body.Threads[0].Id
	if thread != 1 {
		t.Fatalf("script thread id = %d, want 1", thread)
	}
	send("stackTrace", dap.StackTraceArguments{ThreadId: thread})
	frame := read().(*dap.StackTraceResponse).Body.StackFrames[0]
	if frame.Source.Path != file || frame.Line != line || frame.Column != column {
		t.Fatalf("wrong editor location: %+v", frame)
	}
	send("scopes", dap.ScopesArguments{FrameId: frame.Id})
	ref := read().(*dap.ScopesResponse).Body.Scopes[0].VariablesReference
	send("variables", dap.VariablesArguments{VariablesReference: ref})
	v := read().(*dap.VariablesResponse).Body.Variables[0]
	if v.Name != "data" || v.Value != "7" || v.Type != "int" {
		t.Fatalf("variable: %+v", v)
	}
	driver.Continue(thread)
	_ = read().(*dap.OutputEvent)
	send("pause", dap.PauseArguments{ThreadId: thread})
	_ = read().(*dap.PauseResponse)
	_ = read().(*dap.OutputEvent)
	if stop := read().(*dap.StoppedEvent).Body; stop.Reason != "pause" || stop.ThreadId != thread || len(stop.HitBreakpointIds) != 0 {
		t.Fatalf("pause stop: %+v", stop)
	}
	for _, action := range []string{"next", "stepIn", "stepOut"} {
		send(action, map[string]int{"threadId": thread})
		if res := read().(dap.ResponseMessage).GetResponse(); res.Command != action {
			t.Fatalf("step acknowledgment: %+v", res)
		}
		if output := read().(*dap.OutputEvent).Body.Output; output != action+"\n" {
			t.Fatalf("engine received %q for %s", output, action)
		}
		body := read().(*dap.StoppedEvent).Body
		if body.Reason != "step" || len(body.HitBreakpointIds) != 0 {
			t.Fatalf("step stop: %+v", body)
		}
	}

	return thread
}

func requestResponse(t *testing.T, s *session, req dap.RequestMessage) dap.ResponseMessage {
	t.Helper()
	var out bytes.Buffer
	previous := s.write
	s.write = recordMessages(&out)
	s.handleRequest(t.Context(), req)
	s.write = previous
	msg, err := dap.ReadProtocolMessage(bufio.NewReader(&out))
	if err != nil {
		t.Fatal(err)
	}
	return msg.(dap.ResponseMessage)
}

func TestPauseBeforeFirstBinding(t *testing.T) {
	b := &testBackend{commands: make(chan string, 3)}
	s := session{backend: b, run: &engineRun{queue: make(chan any)}, write: recordMessages(io.Discard)}
	pause := func(thread int) bool {
		t.Helper()
		return requestResponse(t, &s, &dap.PauseRequest{
			Request: dap.Request{Command: "pause"}, Arguments: dap.PauseArguments{ThreadId: thread},
		}).GetResponse().Success
	}
	if pause(2) || !pause(1) || !pause(1) || len(b.commands) != 0 {
		t.Fatal("pause must wait for the first binding on the script thread")
	}
	lines := executableLines{"Game.spx": {7}}
	s.handleEngineEvent(lines)
	if !pause(1) || len(b.commands) != 1 || <-b.commands != spxdebug.Pause {
		t.Fatal("expected a single pause after binding")
	}
	s.handleEngineEvent(lines)
	if len(b.commands) != 0 || s.run.pausePending {
		t.Fatal("a pending pause survived a rebuild")
	}
}

func TestRejectedStepKeepsStop(t *testing.T) {
	b := &testBackend{failResume: errors.New("runtime upgrade required")}
	loc := &inspection{}
	for _, tc := range []struct {
		thread  int
		stop    *inspection
		message string
	}{
		{1, loc, b.failResume.Error()},
		{2, loc, "No suspended script on this thread"},
		{1, nil, "No suspended script on this thread"},
	} {
		s := session{backend: b, stopped: tc.stop}
		msg := requestResponse(t, &s, &dap.NextRequest{Request: dap.Request{Command: "next"}, Arguments: dap.NextArguments{ThreadId: tc.thread}})
		if res := msg.GetResponse(); res.Success || res.Message != tc.message || s.stopped != tc.stop {
			t.Fatalf("thread %d: response %+v, stop %+v", tc.thread, res, s.stopped)
		}
	}
}

func TestEngineExitBeforeProcessStarted(t *testing.T) {
	var out bytes.Buffer
	s := session{initialized: true, run: &engineRun{}, write: recordMessages(&out)}
	client := debugtest.NewDAPClient(t, nil, &out)
	// Launch with no arguments uses the default project. Its response remains
	// pending until the engine reports a process or exits.
	s.handleRequest(t.Context(), &dap.LaunchRequest{Request: dap.Request{Command: "launch"}})
	_ = client.ReadSuccess().(*dap.InitializedEvent)
	s.reportExit()
	const want = "engine exited before reporting its process"
	if res := client.ReadMessage().(*dap.ErrorResponse); res.Command != "launch" || res.Message != want {
		t.Fatalf("launch response: %+v", res)
	}
	if msg := client.ReadSuccess().(*dap.OutputEvent); msg.Body.Category != "stderr" || msg.Body.Output != want+"\n" {
		t.Fatalf("startup diagnostic: %+v", msg.Body)
	}
	client.ExpectExit(1)
}

func TestQueuedEventsOwnTheirSnapshots(t *testing.T) {
	queue := make(chan any, 2)
	sink := engineEvents{ctx: t.Context(), queue: queue}
	lines := []int{7}
	vars := []spxdebug.Variable{{Name: "count", Value: "1"}}
	files := map[string][]int{"Game.spx": lines, "./Game.spx": {9, 3, 9}}
	sink.Loaded(files)
	delete(files, "Game.spx")
	receiver := &spxdebug.Variable{Name: "this", Children: vars}
	frames := []spxdebug.Frame{{Source: "Game.spx", Line: 7, Variables: vars, Receiver: receiver}}
	sink.Stopped(spxdebug.Stop{Frames: frames})
	frames[0].Line = 9
	receiver.Name = "changed"
	lines[0], vars[0].Value = 8, "2" // backend reuses buffers before the editor reads
	if got := (<-queue).(executableLines)["Game.spx"]; !slices.Equal(got, []int{3, 7, 9}) {
		t.Fatalf("queued executable lines = %v", got)
	}
	if got := (<-queue).(spxdebug.Stop); got.Frames[0].Variables[0].Value != "1" || got.Frames[0].Receiver.Name != "this" || got.Frames[0].Receiver.Children[0].Value != "1" || got.Frames[0].Line != 7 || got.Reason != "breakpoint" {
		t.Fatalf("queued stop = %+v", got)
	}
}

func TestRebindReleasesSuspendedScript(t *testing.T) {
	var out bytes.Buffer
	s := session{write: recordMessages(&out), run: &engineRun{}}
	client := debugtest.NewDAPClient(t, nil, &out)
	lines := executableLines{"Game.spx": {7}}
	stop := spxdebug.Stop{Reason: "breakpoint", Frames: []spxdebug.Frame{{
		Source: "Game.spx", Line: 7, Variables: []spxdebug.Variable{{Name: "count", Value: "1"}},
	}}}
	s.handleEngineEvent(lines)
	s.handleEngineEvent(stop)
	_ = client.ReadSuccess().(*dap.StoppedEvent)
	frame := s.stopped.frames[0].Id
	ref := s.stopped.scopes(frame).Scopes[0].VariablesReference

	// BuildFS can replace the program without a DAP restart or a line change.
	s.handleEngineEvent(lines)
	if s.stopped != nil {
		t.Fatal("a rebuilt program retained the previous stop")
	}
	if got := client.ReadSuccess().(*dap.ContinuedEvent).Body; got.ThreadId != scriptThreadID || !got.AllThreadsContinued {
		t.Fatalf("continued after rebind: %+v", got)
	}
	s.handleEngineEvent(lines) // A running script needs no additional continued event.
	s.handleEngineEvent(stop)
	_ = client.ReadSuccess().(*dap.StoppedEvent)
	if len(s.stopped.scopes(frame).Scopes) != 0 || len(s.stopped.variables(dap.VariablesArguments{VariablesReference: ref}).Variables) != 0 {
		t.Fatal("the new stop reused handles from the old program")
	}
}

func TestInspectSuspendedCalls(t *testing.T) {
	s := session{}
	values := []spxdebug.Variable{{Name: "id", Value: "99"}}
	fields := []spxdebug.Variable{
		{Name: "id", Value: "1"},
		{Name: "gid", Value: "2"},
		{Name: "scores", Type: "[]int", Indexed: true, Children: []spxdebug.Variable{{Name: "[0]", Value: "3"}, {Name: "[1]", Value: "7"}}},
	}
	calls := []spxdebug.Frame{
		{Source: "Calf.spx", Line: 5, Function: "score", Variables: values, Receiver: &spxdebug.Variable{Name: "this", Type: "*main.Calf", Value: "*main.Calf", Children: fields}},
		{Source: "main.spx", Line: 10, Function: "main", Variables: []spxdebug.Variable{{Name: "score", Value: "42"}}},
	}
	s.stopped = s.inspect(calls)
	// A stop without frames must leave the current stack and handles usable.
	s.reportStop(spxdebug.Stop{})
	stack := s.stopped.stackTrace(dap.StackTraceArguments{ThreadId: 1, StartFrame: 1, Levels: 1})
	if stack.TotalFrames != 2 || len(stack.StackFrames) != 1 || stack.StackFrames[0].Name != "main" || stack.StackFrames[0].Source.Name != "main.spx" {
		t.Fatalf("paged stack: %+v", stack)
	}
	top, caller := s.stopped.frames[0].Id, stack.StackFrames[0].Id
	if len(s.stopped.groups) != 0 {
		t.Fatal("reading the stack built variable groups")
	}
	evaluate := func(id int, expression string, wantOK bool) dap.EvaluateResponseBody {
		t.Helper()
		msg := requestResponse(t, &s, &dap.EvaluateRequest{Request: dap.Request{Command: "evaluate"}, Arguments: dap.EvaluateArguments{FrameId: id, Expression: expression}})
		if msg.GetResponse().Success != wantOK {
			t.Fatalf("evaluate %q: %+v", expression, msg)
		}
		if wantOK {
			return msg.(*dap.EvaluateResponse).Body
		}
		return dap.EvaluateResponseBody{}
	}
	ref := evaluate(top, "this.scores", true).VariablesReference
	scopes := requestResponse(t, &s, &dap.ScopesRequest{Request: dap.Request{Command: "scopes"}, Arguments: dap.ScopesArguments{FrameId: top}})
	root := scopes.(*dap.ScopesResponse).Body.Scopes[0]
	if s.stopped.locals[1].root != 0 || evaluate(top, "this.scores", true).VariablesReference != ref {
		t.Fatal("scopes should reuse the selected frame without inspecting its caller")
	}
	if len(s.stopped.scopes(ref).Scopes) != 0 {
		t.Fatal("accepted a variable reference as a frame ID")
	}
	if got := s.stopped.variables(dap.VariablesArguments{VariablesReference: caller}); got.Variables == nil || len(got.Variables) != 0 {
		t.Fatalf("expected an empty array for a frame ID used as a variable reference, got %#v", got)
	}
	children := s.stopped.variables(dap.VariablesArguments{VariablesReference: root.VariablesReference}).Variables
	if root.Name != "Script variables" || root.PresentationHint != "locals" || root.NamedVariables != len(children) || len(children) != 4 {
		t.Fatalf("expected this, local id, gid and scores in scope: %+v", root)
	}
	for name, want := range map[string]string{"id": "99", "this.id": "1", "gid": "2", "this.gid": "2", "scores[1]": "7"} {
		if got := evaluate(top, name, true).Result; got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	evaluate(caller, "gid", false)
	if ref == 0 || evaluate(0, "this.scores[1]", true).Result != "7" || evaluate(caller, "score", true).Result != "42" {
		t.Fatal("incorrect value or reference for the selected frame")
	}
	evaluate(caller, "this.scores", false)
	evaluate(top, "len(this.scores)", false)
	for _, path := range []string{"scores", "this.scores"} {
		parent := evaluate(top, path, true)
		page := s.stopped.variables(dap.VariablesArguments{VariablesReference: parent.VariablesReference, Start: 1, Count: 1, Filter: "indexed"})
		if parent.IndexedVariables != 2 || len(page.Variables) != 1 || page.Variables[0].EvaluateName != path+"[1]" {
			t.Fatalf("indexed children of %s: %+v", path, page)
		}
	}
	for _, args := range []dap.VariablesArguments{
		{VariablesReference: ref, Filter: "named"},
		{VariablesReference: root.VariablesReference, Filter: "indexed"},
	} {
		if got := s.stopped.variables(args); len(got.Variables) != 0 {
			t.Fatalf("wrong group for %s filter: %+v", args.Filter, got)
		}
	}
	calls[0].Variables = append(values, spxdebug.Variable{Name: "this", Value: "12"})
	s.stopped = s.inspect(calls)
	current := s.stopped.frames[0].Id
	if evaluate(current, "this", true).Result != "12" || evaluate(current, "gid", true).Result != "2" {
		t.Fatal("a local named this should shadow only the receiver")
	}
	evaluate(current, "this.id", false)
	evaluate(top, "this", false)
	if scopes := s.stopped.scopes(top).Scopes; scopes == nil || len(scopes) != 0 {
		t.Fatalf("stale frame returned scopes: %+v", scopes)
	}
	if got := s.stopped.variables(dap.VariablesArguments{VariablesReference: ref}); len(got.Variables) != 0 {
		t.Fatalf("stale reference returned new variables: %+v", got)
	}
}

func TestStructuredMapKeyHasNoEvaluateName(t *testing.T) {
	s := session{}
	entries := []spxdebug.Variable{
		{Name: "entry 0", Children: []spxdebug.Variable{{Name: "key", Value: "complex key"}, {Name: "value", Value: "42"}}},
		{Name: `["ok"]`, Value: "7"},
	}
	stop := s.inspect([]spxdebug.Frame{{Variables: []spxdebug.Variable{{Name: "table", Children: entries}}}})
	frame := stop.scopeFor(stop.frames[0].Id)
	table := frame.expressions["table"]
	entry := stop.variables(dap.VariablesArguments{VariablesReference: table.VariablesReference}).Variables[0]
	pair := stop.variables(dap.VariablesArguments{VariablesReference: entry.VariablesReference}).Variables
	if entry.EvaluateName != "" || len(frame.expressions) != 2 || len(pair) != 2 || pair[1].EvaluateName != "" || pair[1].Value != "42" {
		t.Fatalf("map entry %+v, children %+v, captured paths %v", entry, pair, frame.expressions)
	}
	if sibling := frame.expressions[`table["ok"]`]; sibling == nil || sibling.Value != "7" {
		t.Fatalf("missing literal map entry: %+v", sibling)
	}
}

func recordMessages(out io.Writer) func(dap.Message) error {
	return func(msg dap.Message) error { return dap.WriteProtocolMessage(out, msg) }
}
