// Command compiler builds program.ixb for the base SPX runtime.
package main

import ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
import "github.com/goplus/spx/v4/internal/cmd/ispxbuild"

func main() { ispxbuild.Main(ispx.ReleaseHost{}) }
