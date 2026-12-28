// Package ispxbuild implements the offline compiler for the Web hosts.
package ispxbuild

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	"github.com/goplus/spx/v4/pkg/ispx/publish"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

type outputs struct{ image, plan, manifest, tags string }

func Main(host ispx.ReleaseHost, opts ...compiler.Option) {
	log.SetFlags(0)
	var out outputs
	flag.StringVar(&out.image, "o", ispx.BytecodeFile, "bytecode output file")
	flag.StringVar(&out.plan, "plan", "", "write the linked execution plan to a JSON file")
	flag.StringVar(&out.manifest, "manifest", "", "write release metadata and print its SHA-256 digest")
	flag.StringVar(&out.tags, "runtime-tags", "", "comma-separated build tags of the target runtime")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatalf("usage: %s [flags] PROJECT", filepath.Base(os.Args[0]))
	}
	if err := out.build(flag.Arg(0), host, opts...); err != nil {
		log.Fatal(err)
	}
}

func (o outputs) build(project string, host ispx.ReleaseHost, opts ...compiler.Option) error {
	out := publish.Outputs{Image: o.image, Manifest: o.manifest, Plan: o.plan}
	if o.tags != "" {
		out.Tags = strings.Split(o.tags, ",")
	}
	pin, err := publish.Write(os.DirFS(project), host, out, opts...)
	if err == nil && pin != "" {
		fmt.Println(pin)
	}
	return err
}
