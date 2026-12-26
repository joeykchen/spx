// Package ispxbuild implements the offline compiler for the Web hosts.
package ispxbuild

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/fsys"
)

type outputs struct{ image, plan, manifest, tags string }

func Main(host ispx.ReleaseHost, opts ...compiler.Option) {
	log.SetFlags(0)
	var out outputs
	flag.StringVar(&out.image, "o", "program.ixb", "bytecode output file")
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
	dir, err := fsys.GuardOutputs(os.DirFS(project), o.image, o.plan, o.manifest)
	if err != nil {
		return err
	}
	var m ispx.Release
	var p *ispx.Program
	if o.manifest == "" {
		p, err = compiler.Open(dir, opts...)
	} else {
		p, err = compiler.OpenForRelease(dir, &m, opts...)
	}
	if err != nil {
		return err
	}
	data, err := compiler.MarshalBytecode(p)
	if err != nil {
		return err
	}
	if o.plan != "" || o.manifest != "" {
		linked, image, err := host.Inspect(data, p.EntryPoints())
		if err != nil {
			return err
		}
		m.Image = image
		m.Host = cmp.Or(host.Name, "spx")
		if o.manifest != "" {
			if err := o.describe(dir, &m, host); err != nil {
				return err
			}
		}
		if o.plan != "" {
			if err := fsys.WritePlan(o.plan, o.image, linked, m.Host); err != nil {
				return err
			}
		}
	}
	if err := os.WriteFile(o.image, data, 0644); err != nil || o.manifest == "" {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.WriteFile(o.manifest, raw, 0644); err != nil {
		return err
	}
	fmt.Printf("%x\n", sha256.Sum256(raw))
	return nil
}

func (o outputs) describe(dir fs.FS, m *ispx.Release, host ispx.ReleaseHost) error {
	meta := release.DefaultReleaseMeta()
	ix := moduleVersion("github.com/joeykchen/ixgo2")
	m.Tools = map[string]string{
		"go": runtime.Version(), "xgo": moduleVersion("github.com/goplus/xgo"),
		"ixgo2": ix, "ixgo2gen": ix,
		"spx": meta.SPXVersion, "engine": meta.Runtime.Version,
	}
	m.Extensions = map[string]string{}
	for _, path := range host.Extensions {
		m.Extensions[path] = moduleVersion(path)
	}
	m.Tags = []string{}
	if o.tags != "" {
		m.Tags = strings.Split(o.tags, ",")
	}
	assets, err := ispx.AssetDigests(dir)
	m.Assets = assets
	return err
}

func moduleVersion(path string) string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == path {
				if dep.Replace != nil {
					dep = dep.Replace
				}
				if dep.Version != "" {
					return dep.Version
				}
			}
		}
	}
	return "(devel)"
}
