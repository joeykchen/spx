package main

import (
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/goplus/spx/v4/pkg/ispx/web"
)

func main() {
	if err := web.InitBuilder(web.Published(ispx.ReleaseHost{})); err != nil {
		panic(err)
	}
	select {}
}
