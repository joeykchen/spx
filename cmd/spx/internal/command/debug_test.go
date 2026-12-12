// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

func TestProjectPathResolutionOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	local, linked := "game", filepath.Join("other", "game")
	child := filepath.Join("other", "child")
	for _, dir := range []string{local, linked, child} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Only the debugger follows link before interpreting "..".
	linkErr := os.Symlink(child, "link")
	for _, tc := range []struct {
		command, path, want string
		attach              bool
	}{
		{"clear", "link/../game", local, false},
		{"clearbuild", "link/../game", local, false},
		{"run", "link/../game", local, false},
		{"run", "missing/../game", local, false},
		{"run", "link/../game", linked, true},
		{"debug", "link/../game", linked, false},
	} {
		name := tc.command
		if tc.attach {
			name += " --debug"
		}
		t.Run(name+" "+tc.path, func(t *testing.T) {
			if linkErr != nil && strings.HasPrefix(tc.path, "link/") {
				t.Skipf("symlink unavailable: %v", linkErr)
			}
			cmd := CmdTool{Args: ExtraArgs{CmdName: tc.command, Path: filepath.FromSlash(tc.path), ScriptDebug: tc.attach}}
			spec, ok := findCommand(tc.command)
			if !ok {
				t.Fatalf("unknown command %q", name)
			}
			if err := cmd.prepareCommand(spec, "unused", "project"); err != nil {
				t.Fatal(err)
			}
			if tc.command == "debug" {
				if err := cmd.selectDebugProject(adapter.RunConfig{Mode: "launch", Project: cmd.Args.Path}); err != nil {
					t.Fatal(err)
				}
			}
			assertSameDirectory(t, cmd.TargetDir, tc.want)
			if cmd.Args.Path != cmd.TargetDir || cmd.ProjectDir != filepath.Join(cmd.TargetDir, "project") {
				t.Fatalf("inconsistent project paths: %q, %q, %q", cmd.TargetDir, cmd.Args.Path, cmd.ProjectDir)
			}
		})
	}
}

func TestDebugSessionRequiresMatchingRequest(t *testing.T) {
	for _, tt := range []struct {
		mode     string
		terminal bool
		want     string
	}{
		{"launch", true, "use an attach request"},
		{"attach", false, "use a launch request"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			s := &debugSession{cmd: &CmdTool{Args: ExtraArgs{ScriptDebug: tt.terminal}}}
			err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: tt.mode, Project: t.TempDir()}, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMissingProjectRejectsDAPStart(t *testing.T) {
	for _, mode := range []string{"launch", "attach"} {
		t.Run(mode, func(t *testing.T) {
			missing := filepath.Join(t.TempDir(), "missing")
			project := missing + filepath.FromSlash("/..")
			backend := &debugSession{cmd: &CmdTool{TargetDir: project, Args: ExtraArgs{ScriptDebug: mode == "attach"}}}
			server, editor := net.Pipe()
			defer editor.Close()
			editor.SetDeadline(time.Now().Add(5 * time.Second))
			done := make(chan error, 1)
			go func() { done <- adapter.Serve(t.Context(), server, server, project, backend) }()
			client := debugtest.NewDAPClient(t, editor, editor)
			client.Send("initialize", nil)
			_ = client.ReadSuccess().(*dap.InitializeResponse)
			for _, command := range []string{mode, "restart"} {
				start := client.Send(command, nil)
				if command == mode {
					_ = client.ReadSuccess().(*dap.InitializedEvent)
					client.Send("configurationDone", nil)
					_ = client.ReadSuccess().(*dap.ConfigurationDoneResponse)
				}
				res := client.ReadMessage().(dap.ResponseMessage).GetResponse()
				if res.RequestSeq != start || res.Command != command || res.Success || !strings.Contains(res.Message, missing) {
					t.Fatalf("startup response = %+v", res)
				}
				if diagnostic := client.ReadSuccess().(*dap.OutputEvent).Body; diagnostic.Category != "stderr" || !strings.Contains(diagnostic.Output, missing) {
					t.Fatalf("startup diagnostic = %+v", diagnostic)
				}
				client.ExpectExit(1)
			}
			client.Disconnect(nil)
			if err := <-done; (err != nil) != (mode == "attach") {
				t.Fatalf("terminal result = %v", err)
			}
		})
	}
}

func TestDebugExitError(t *testing.T) {
	malformed := errors.New("unexpected script debugger event")
	if err := debugExitError(true, malformed, nil); !errors.Is(err, malformed) {
		t.Fatalf("successful process exit hid wire error: %v", err)
	}
	exitErr := errors.New("engine failed")
	if err := debugExitError(true, malformed, exitErr); !errors.Is(err, malformed) || !errors.Is(err, exitErr) {
		t.Fatalf("wire and engine failed together: %v", err)
	}
	if err := debugExitError(true, net.ErrClosed, exitErr); !errors.Is(err, exitErr) {
		t.Fatalf("socket cleanup hid engine exit: %v", err)
	}
	if err := debugExitError(false, net.ErrClosed, nil); err == nil || !strings.Contains(err.Error(), "before connecting") {
		t.Fatalf("missing bridge diagnostic: %v", err)
	}
}

type recordedDebugOutput struct {
	spxdebug.Events
	text string
}

func (r *recordedDebugOutput) Output(category, s string) { r.text += category + ": " + s }

func TestDebugOutputAfterDetach(t *testing.T) {
	events := new(recordedDebugOutput)
	ctx, detach := context.WithCancel(t.Context())
	defer detach()
	w := newDebugOutput(events, ctx, "stderr")
	for _, chunk := range []string{"one\xe7", "\x8c", "\xab\xf0"} {
		if n, err := io.WriteString(w, chunk); n != len(chunk) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	detach()
	if n, err := io.WriteString(w, "two"); n != 3 || err != nil {
		t.Fatalf("Write after detach = %d, %v", n, err)
	}
	if err := w.Close(); err != nil || events.text != "stderr: onestderr: 猫" {
		t.Fatalf("Close = %v, editor output = %q", err, events.text)
	}
}
