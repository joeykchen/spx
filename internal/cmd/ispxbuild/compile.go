// Package ispxbuild implements the offline compiler for the Web hosts.
package ispxbuild

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/fsys"
)

func Main(host string, register ispx.Registration, opts ...compiler.Option) {
	log.SetFlags(0)
	out := flag.String("o", "program.ixb", "bytecode output file")
	plan := flag.String("plan", "", "write the linked execution plan to a JSON file")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatalf("usage: %s [-o program.ixb] [-plan plan.json] PROJECT", filepath.Base(os.Args[0]))
	}
	if err := build(flag.Arg(0), *out, *plan, host, register, opts...); err != nil {
		log.Fatal(err)
	}
}

func build(project, out, plan, host string, register ispx.Registration, opts ...compiler.Option) error {
	dir, err := fsys.GuardOutputs(os.DirFS(project), out, plan)
	if err != nil {
		return err
	}
	p, err := compiler.Open(dir, opts...)
	if err != nil {
		return err
	}
	data, err := compiler.MarshalBytecode(p)
	if err != nil {
		return err
	}
	if plan != "" {
		// Publishing renumbers functions. Link the final image without running init.
		var bindings []ispx.Registration
		if register != nil {
			bindings = append(bindings, register)
		}
		linked, err := ispx.LoadBytecode(data, bindings...)
		if err != nil {
			return err
		}
		if err := fsys.WritePlan(plan, out, linked.Code, host); err != nil {
			return err
		}
	}
	return os.WriteFile(out, data, 0644)
}
