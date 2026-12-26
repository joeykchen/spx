package main

import (
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/aihost"
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/transport"
	"github.com/goplus/spx/v4/pkg/ispx/web"
)

func main() {
	transport.Init()
	if err := web.InitBuilder(web.Published(aihost.Host())); err != nil {
		panic(err)
	}
	select {}
}
