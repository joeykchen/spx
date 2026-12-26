//go:build !js || !wasm

package web

import ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"

// Native preview tests exercise the same loader and session lifecycle.
func installBridge()               {}
func preparePreview(*ispx.Program) {}
