//go:build !spx_interpreter || !js || !wasm

package spx

// Go projects can open directories and local or remote archives. The Web
// interpreter mounts the project's file table before starting the game.
import (
	_ "github.com/goplus/spx/v4/fs/asset"
	_ "github.com/goplus/spx/v4/fs/zip"
)
