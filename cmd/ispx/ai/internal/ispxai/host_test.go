package ispxai

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/goplus/builder/tools/ai"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

type testTransport struct {
	args     map[string]any
	requests []ai.Request
}

func mockTransport(t *testing.T, args map[string]any) *testTransport {
	t.Helper()
	transport := &testTransport{args: args}
	previous := ai.DefaultTransport()
	ai.SetDefaultTransport(transport)
	t.Cleanup(func() { ai.SetDefaultTransport(previous) })
	return transport
}

func TestDuplicateExtension(t *testing.T) {
	_, err := compiler.Compile(map[string][]byte{"main.spx": nil}, Extension(), Extension())
	if err == nil || !strings.Contains(err.Error(), PackagePath) || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate AI registration: %v", err)
	}
}

func TestPlayerDispatchesScriptCommands(t *testing.T) {
	for _, function := range []string{"XGot_Player_XGox_OnCmd", "XGot_Player_XGox_OnCmd__0"} {
		t.Run(function, func(t *testing.T) {
			run := compileScript(t, fmt.Sprintf(`
package main

import "github.com/goplus/builder/tools/ai"

type Move struct {
	Steps int
	Message string
}

func Run(handlerErr error) (int, int, string, error) {
    var player ai.Player
    var calls, steps int
    var message string
    var interactionErr error
    player.OnErr__0(func(err error) { interactionErr = err })
    player.SetRole__0("helper", map[string]any{"role": "test"})
    ai.%s(&player, func(command Move) error {
        calls++
        steps, message = command.Steps, command.Message
        return handlerErr
    })
    player.Think__0("move forward", map[string]any{"count":7})
    return calls, steps, message, interactionErr
}
`, function))
			for _, test := range []struct {
				name       string
				handlerErr error
				wantResult ai.CommandResult
			}{
				{name: "success", wantResult: ai.CommandResult{Success: true}},
				{name: "handler error", handlerErr: errors.New("move blocked"), wantResult: ai.CommandResult{ErrorMessage: "move blocked"}},
				{name: "break", handlerErr: ai.Break},
			} {
				t.Run(test.name, func(t *testing.T) {
					transport := mockTransport(t, map[string]any{"Steps": float64(7), "Message": "hello"})

					result, err := run.Call(ixgo2.Error(test.handlerErr))
					if err != nil {
						t.Fatal(err)
					}
					values := result.Results()
					calls, steps, message, interactionErr := values[0].Int(), values[1].Int(), values[2].Text(), values[3].Interface()
					if interactionErr != nil {
						t.Fatalf("run command: %v", interactionErr)
					}
					if calls != 1 || steps != 7 || message != "hello" {
						t.Fatalf("handler calls = %d, arguments = (%d, %q)", calls, steps, message)
					}
					wantRequests := 2
					if test.handlerErr == ai.Break {
						wantRequests = 1
					}
					if len(transport.requests) != wantRequests {
						t.Fatalf("transport requests = %d, want %d", len(transport.requests), wantRequests)
					}
					if req := transport.requests[0]; req.Role != "helper" || req.RoleContext["role"] != "test" || req.Content != "move forward" || req.Context["count"] != 7 {
						t.Fatalf("request = %#v", req)
					}
					wantSpecs := []ai.CommandSpec{{
						Name:        "Move",
						Description: "Command Move",
						Parameters: []ai.CommandParamSpec{
							{Name: "Steps", Schema: ai.CommandValueSpec{Type: "integer"}},
							{Name: "Message", Schema: ai.CommandValueSpec{Type: "string"}},
						},
					}}
					if got := transport.requests[0].CommandSpecs; !reflect.DeepEqual(got, wantSpecs) {
						t.Fatalf("command specs = %#v, want %#v", got, wantSpecs)
					}
					if wantRequests == 2 {
						history := transport.requests[1].History
						if len(history) != 1 || history[0].ExecutedCommandResult == nil {
							t.Fatalf("command history = %#v", history)
						}
						if got := *history[0].ExecutedCommandResult; got != test.wantResult {
							t.Fatalf("command result = %#v, want %#v", got, test.wantResult)
						}
					}
				})
			}
		})
	}
}

func TestPlayerCommandFields(t *testing.T) {
	transport := mockTransport(t, map[string]any{
		"Point": map[string]any{"X": float64(7), "Y": "here"},
		"Path":  []any{map[string]any{"X": float64(6), "Y": " to "}},
		"End":   []any{map[string]any{"X": float64(3), "Y": "there"}},
		"Steps": []any{float64(3), float64(4)},
		"Tags":  []any{"hi", "bye"},
	})
	run := compileScript(t, `package main
import "github.com/goplus/builder/tools/ai"

type Position struct { X int; hidden [2]int; Y string }
type Move struct {
    ignored int
    Point Position `+"`desc:\"target\"`"+`
    Path []Position
    End [1]Position
    Steps []int
    Tags [2]string
}

func Run() (int, string, error) {
    var player ai.Player
    var steps int
    var where string
    var fault error
    player.onErr err => { fault = err }
    player.onCmd Move, m => {
        steps = m.Point.X + m.Path[0].X + m.End[0].X + m.Steps[1] + m.Path[0].hidden[0]
        where = m.Point.Y + m.Path[0].Y + m.End[0].Y + "/" + m.Tags[1]
        return ai.Break
    }
    player.think "move"
    return steps, where, fault
}
`)
	result, err := run.Call()
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Interface(); !reflect.DeepEqual(got, []any{20, "here to there/bye", nil}) {
		t.Fatalf("command result = %#v", got)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("expected ai.Break, requests = %d", len(transport.requests))
	}
	if point := transport.requests[0].CommandSpecs[0].Parameters[0]; point.Name != "Point" || point.Description != "target" {
		t.Fatalf("first parameter = %#v", point)
	}
}

func TestPlayerErrorHandlers(t *testing.T) {
	run := compileScript(t, `package main
import "github.com/goplus/builder/tools/ai"

func Run() (string, int) {
    var player ai.Player
    var message string
    var calls int
    player.onErr err => { message = err.Error() }
    player.think ""
    player.onErr () => { calls++ }
    player.think "run"
    return message, calls
}
`)
	result, err := run.Call()
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Interface(); !reflect.DeepEqual(got, []any{"missing content", 1}) {
		t.Fatalf("errors = %#v", got)
	}
}

func TestPlayerCommandValidation(t *testing.T) {
	for _, test := range []struct {
		commandType string
		wantError   string
	}{
		{commandType: "int", wantError: "AI command must be a struct type"},
		{commandType: "any", wantError: "AI command must be a struct type"},
		{commandType: "*int", wantError: "AI command must be a struct type"},
		{commandType: "struct{ Steps int }", wantError: `invalid AI command name "": must not be empty`},
	} {
		t.Run(test.commandType, func(t *testing.T) {
			run := compileScript(t, fmt.Sprintf(`
package main

import "github.com/goplus/builder/tools/ai"

func Run() {
	ai.XGot_Player_XGox_OnCmd(new(ai.Player), func(command %s) error { return nil })
}
`, test.commandType))
			_, err := run.Call()
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("register invalid command error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func (t *testTransport) Interact(_ context.Context, request ai.Request) (ai.Response, error) {
	t.requests = append(t.requests, request)
	if len(t.requests) == 1 {
		return ai.Response{
			CommandName: "Move",
			CommandArgs: t.args,
		}, nil
	}
	return ai.Response{}, nil
}

func (*testTransport) Archive(context.Context, []ai.Turn, string) (ai.ArchivedHistory, error) {
	return ai.ArchivedHistory{}, errors.New("unexpected history archive")
}

func compileScript(t *testing.T, src string) *ixgo2.Func {
	t.Helper()
	h := compiler.NewHost()
	if err := RegisterChecked(&h); err != nil {
		t.Fatal(err)
	}
	p, err := h.Compile(map[string][]byte{"commands.xgo": []byte(src)})
	if err != nil {
		t.Fatal(err)
	}
	i, err := p.New()
	if err != nil {
		t.Fatal(err)
	}
	run, err := i.Bind("Run")
	if err != nil {
		t.Fatal(err)
	}
	return run
}
