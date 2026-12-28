// Command compiler builds program.ixb for the base SPX runtime.
package main

import (
	"github.com/goplus/spx/v4/internal/cmd/ispxbuild"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

func main() { ispxbuild.Main(ispx.NewReleaseHost()) }
