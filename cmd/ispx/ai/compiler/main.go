// Command compiler builds program.ixb for the Builder AI runtime.
package main

import (
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai"
	aibindings "github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai/runtime"
	"github.com/goplus/spx/v4/internal/cmd/ispxbuild"
)

func main() {
	ispxbuild.Main("spx-ai", aibindings.RegisterBindings, ispxai.Extension())
}
