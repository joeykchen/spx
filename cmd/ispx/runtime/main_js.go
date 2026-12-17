package main

import "github.com/goplus/spx/v4/pkg/ispx/web"

func main() {
	if err := web.InitBuilder(web.Bytecode()); err != nil {
		panic(err)
	}
	select {}
}
