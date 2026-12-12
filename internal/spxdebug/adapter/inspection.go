// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"go/token"
	"path/filepath"
	"strings"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
)

const scriptThreadID = 1

// Frame IDs and variable references occupy consecutive ranges in each
// stop. The session never reuses an ID after resume.
type inspection struct {
	frames     []dap.StackFrame
	locals     []frameVariables
	groups     []variableGroup
	lastHandle *int // Shared across stops in this session.
}

func (stop *inspection) newHandle() int {
	(*stop.lastHandle)++
	return *stop.lastHandle
}

func byHandle[T any](items []T, first, id int) *T {
	i := id - first
	if i < 0 || i >= len(items) {
		return nil
	}
	return &items[i]
}

func (stop *inspection) group(ref int) *variableGroup {
	if stop == nil || len(stop.frames) == 0 {
		return nil
	}
	return byHandle(stop.groups, stop.frames[0].Id+len(stop.frames), ref)
}

type frameVariables struct {
	pending     *spxdebug.Frame
	root        int
	expressions map[string]*dap.Variable // Points into immutable variable groups.
}

type variableGroup struct {
	indexed bool
	vars    []dap.Variable
}

func (s *session) reportStop(stop spxdebug.Stop) {
	if len(stop.Frames) == 0 {
		return
	}
	s.stopped = s.inspect(stop.Frames)
	top := stop.Frames[0]
	body := dap.StoppedEventBody{Reason: stop.Reason, ThreadId: scriptThreadID}
	if stop.Reason == "breakpoint" {
		body.HitBreakpointIds = s.breakpoints[top.Source].hitIDs(top.Line)
	}
	s.event("stopped", &dap.StoppedEvent{Body: body})
}

func (s *session) evaluate(q *dap.EvaluateRequest) {
	if s.stopped == nil {
		s.reject(q, "No suspended script to inspect")
		return
	}
	frameID := q.Arguments.FrameId
	if frameID == 0 {
		frameID = s.stopped.frames[0].Id
	}
	frame := s.stopped.scopeFor(frameID)
	v := frame.expressions[strings.TrimSpace(q.Arguments.Expression)]
	if v == nil {
		s.reject(q, "No captured variable with this name or field/index path in the selected frame")
		return
	}
	s.respond(q, &dap.EvaluateResponse{Body: dap.EvaluateResponseBody{
		Result: v.Value, Type: v.Type, VariablesReference: v.VariablesReference,
		NamedVariables: v.NamedVariables, IndexedVariables: v.IndexedVariables,
	}})
}

func (s *session) inspect(frames []spxdebug.Frame) *inspection {
	stop := &inspection{
		frames:     make([]dap.StackFrame, len(frames)),
		locals:     make([]frameVariables, len(frames)),
		lastHandle: &s.lastHandle,
	}
	var src *dap.Source
	for i, frame := range frames {
		name := frame.Function
		if name == "" {
			name = filepath.Base(frame.Source)
		}
		// Recursive frames can share a source, but different lines may
		// select different editor aliases for the same script.
		if i == 0 || frame.Source != frames[i-1].Source || frame.Line != frames[i-1].Line {
			src = s.frameSource(frame.Source, frame.Line)
		}
		stop.frames[i] = dap.StackFrame{
			Id: stop.newHandle(), Name: name, Source: src,
			Line: frame.Line - s.lineOffset, Column: s.firstColumn,
		}
		if len(frame.Variables) != 0 || frame.Receiver != nil {
			stop.locals[i].pending = &frames[i]
		}
	}
	return stop
}

// Scopes and evaluate can arrive in either order. Index a frame only on
// its first request, then reuse its handles for the rest of this stop.
func (stop *inspection) scopeFor(frameID int) frameVariables {
	if stop == nil || len(stop.frames) == 0 {
		return frameVariables{}
	}
	frame := byHandle(stop.locals, stop.frames[0].Id, frameID)
	if frame == nil {
		return frameVariables{}
	}
	if frame.pending != nil {
		vars := scopeVariables(*frame.pending)
		frame.expressions = make(map[string]*dap.Variable, len(vars))
		frame.root = stop.addGroup(nil, vars, frame.expressions)
		frame.pending = nil
	}
	return *frame
}

// XGo resolves an unqualified name to the innermost local before looking on
// the receiver. Keep the qualified path available even when a local hides it.
func scopeVariables(frame spxdebug.Frame) []spxdebug.Variable {
	receiver := frame.Receiver
	if receiver == nil {
		return frame.Variables
	}
	vars := make([]spxdebug.Variable, 0, len(frame.Variables)+len(receiver.Children)+1)
	vars = append(vars, frame.Variables...)
	locals := make(map[string]bool, len(vars))
	for _, v := range vars {
		locals[v.Name] = true
	}
	if !locals[receiver.Name] {
		locals[receiver.Name] = true
		vars = append(vars, *receiver)
	}
	for _, field := range receiver.Children {
		if !locals[field.Name] {
			vars = append(vars, field)
		}
	}
	return vars
}

// A nil parent denotes the frame's root scope.
func (stop *inspection) addGroup(parent *dap.Variable, values []spxdebug.Variable, expressions map[string]*dap.Variable) int {
	if len(values) == 0 {
		return 0
	}
	vars := make([]dap.Variable, len(values))
	for i, value := range values {
		vars[i] = dap.Variable{
			Name: value.Name, Type: value.Type, Value: value.Value,
			EvaluateName: evaluateName(parent, value.Name),
		}
		v := &vars[i]
		if value.Indexed {
			v.IndexedVariables = len(value.Children)
		} else {
			v.NamedVariables = len(value.Children)
		}
		v.VariablesReference = stop.addGroup(v, value.Children, expressions)
		if v.EvaluateName != "" {
			expressions[v.EvaluateName] = v
		}
	}
	group := variableGroup{indexed: parent != nil && parent.IndexedVariables > 0, vars: vars}
	stop.groups = append(stop.groups, group)
	return stop.newHandle()
}

// A display-only entry and all its descendants have no expression path.
func evaluateName(parent *dap.Variable, name string) string {
	if parent != nil && parent.EvaluateName == "" {
		return ""
	}
	if token.IsIdentifier(name) {
		if parent == nil {
			return name
		}
		return parent.EvaluateName + "." + name
	}
	if parent != nil && strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]") {
		return parent.EvaluateName + name
	}
	return ""
}

func page[T any](values []T, start, count int) []T {
	values = values[min(max(start, 0), len(values)):]
	if count > 0 {
		values = values[:min(count, len(values))]
	}
	return values
}

func (stop *inspection) stackTrace(args dap.StackTraceArguments) dap.StackTraceResponseBody {
	if stop == nil || args.ThreadId != scriptThreadID {
		return dap.StackTraceResponseBody{StackFrames: []dap.StackFrame{}}
	}
	return dap.StackTraceResponseBody{StackFrames: page(stop.frames, args.StartFrame, args.Levels), TotalFrames: len(stop.frames)}
}

func (stop *inspection) variables(args dap.VariablesArguments) dap.VariablesResponseBody {
	body := dap.VariablesResponseBody{Variables: []dap.Variable{}}
	g := stop.group(args.VariablesReference)
	if g == nil || g.indexed && args.Filter == "named" || !g.indexed && args.Filter == "indexed" {
		return body
	}
	body.Variables = page(g.vars, args.Start, args.Count)
	return body
}

func (stop *inspection) scopes(frameID int) dap.ScopesResponseBody {
	body := dap.ScopesResponseBody{Scopes: []dap.Scope{}}
	if frame := stop.scopeFor(frameID); frame.root != 0 {
		body.Scopes = append(body.Scopes, dap.Scope{
			Name: "Script variables", PresentationHint: "locals",
			VariablesReference: frame.root, NamedVariables: len(stop.group(frame.root).vars),
		})
	}
	return body
}
