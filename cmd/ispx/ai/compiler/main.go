// Command compiler builds program.ixb for the Builder AI runtime.
package main

import (
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/aihost"
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai"
	"github.com/goplus/spx/v4/internal/cmd/ispxbuild"
)

func main() {
	ispxbuild.Main(aihost.Host(), ispxai.Extension())
}
