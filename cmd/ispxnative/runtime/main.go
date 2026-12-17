//go:build !js || !wasm

// Command runtime builds a desktop shared library for published SPX projects.
package main

import (
	"github.com/goplus/spx/v4/pkg/ispx/native"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

func main() { native.Main(ispx.Open) }
