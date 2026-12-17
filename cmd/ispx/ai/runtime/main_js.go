package main

import (
	aibindings "github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai/runtime"
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/transport"
	"github.com/goplus/spx/v4/pkg/ispx/web"
)

func main() {
	transport.Init()
	if err := web.InitBuilder(web.Bytecode(aibindings.RegisterBindings)); err != nil {
		panic(err)
	}
	select {}
}
