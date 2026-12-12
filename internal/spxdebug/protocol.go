// SPDX-License-Identifier: Apache-2.0

// Package spxdebug contains the local protocol between the SPX native
// interpreter and the editor's debug adapter.
package spxdebug

import "github.com/goplus/ixgo/xgodebug/model"

const (
	AddrEnv  = "SPX_DEBUG_ADDR"
	TokenEnv = "SPX_DEBUG_TOKEN"
)

// The wire names are shared by the native probe and its host. StepOver uses
// the same name as the corresponding Debug Adapter Protocol request.
const (
	Hello       = "hello"
	Breakpoints = "breakpoints"
	Locations   = "locations"
	Stopped     = "stopped"
	Pause       = model.Pause
	Continue    = model.Continue
	StepOver    = model.StepOver
	StepIn      = model.StepIn
	StepOut     = model.StepOut
)

// Events receives engine output and source locations resolved against the
// project root. Loaded replaces the program and invalidates its previous stop,
// even when the new program has the same executable lines.
// A stop is reported only once the host can resume the script.
type Events interface {
	Loaded(locations map[string][]int)
	Stopped(Stop)
	Output(category, text string)
}

type Stop = model.Stop
type Frame = model.Frame
type Variable = model.Variable

// Message is one newline-delimited JSON object. Source paths in both
// directions are relative to the project root and use slash separators.
type Message struct {
	Type          string           `json:"type"`
	Token         string           `json:"token,omitempty"`
	SupportsStep  bool             `json:"supportsStep,omitempty"`
	SupportsPause bool             `json:"supportsPause,omitempty"`
	Breakpoints   map[string][]int `json:"breakpoints,omitempty"`
	Locations     map[string][]int `json:"locations,omitempty"`
	Stop
}

func IsResume(action string) bool { return model.IsResume(action) }
