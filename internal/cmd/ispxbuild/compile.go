// Package ispxbuild implements the offline compiler for the Web hosts.
package ispxbuild

import (
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/goplus/ixgo2/fsys"
	ixgo2 "github.com/goplus/ixgo2/runtime"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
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
		if err := writePlan(plan, data, host, register); err != nil {
			return err
		}
	}
	return os.WriteFile(out, data, 0644)
}

func writePlan(path string, data []byte, host string, register ispx.Registration) error {
	// Publishing renumbers functions. Link the final image without running init.
	var bindings []ispx.Registration
	if register != nil {
		bindings = append(bindings, register)
	}
	p, err := ispx.LoadBytecode(data, bindings...)
	if err != nil {
		return err
	}
	snapshot, err := ixgo2.SnapshotPlan(p.Code, host)
	if err != nil {
		return err
	}
	report, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	return os.WriteFile(path, report, 0600)
}
