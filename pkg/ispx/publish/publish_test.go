package publish

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/internal/memfs"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

func TestFailedReleaseKeepsMetadata(t *testing.T) {
	dir := t.TempDir()
	out := Outputs{Image: filepath.Join(dir, ispx.BytecodeFile), Manifest: filepath.Join(dir, ispx.ManifestFile)}
	for _, path := range []string{out.Image, out.Manifest} {
		if err := os.WriteFile(path, []byte("prior"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files := memfs.FS{"main.spx": []byte("missing()")}
	if pin, err := Write(files, ispx.NewReleaseHost(), out); pin != "" || err == nil {
		t.Fatal("failed compile published metadata", err, pin)
	}
	for _, path := range []string{out.Image, out.Manifest} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "prior" {
			t.Fatal(path, err, string(data))
		}
	}
}

func TestWriteSeparateHosts(t *testing.T) {
	for n := range 4 {
		name := fmt.Sprintf("report%d", n)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			files := memfs.FS{"main.xgo": []byte(fmt.Sprintf("%s %d", name, n))}
			got := -1
			register := func(b ixgo2.Bindings) { b[name] = func(v int) { got = v } }
			host := ispx.NewReleaseHost()
			host.Registrations = []ispx.Registration{register}
			out := Outputs{Image: filepath.Join(dir, ispx.BytecodeFile)}
			if _, err := Write(files, host, out, xgo.WithBindings(register)); err != nil || got != -1 {
				t.Fatal(err, got)
			}
			p, err := host.OpenProject(os.DirFS(dir), nil)
			if err != nil {
				t.Fatal(err)
			}
			if status, err := p.RunSession(); err != nil || status != 0 || got != n {
				t.Fatal(status, err, got)
			}
			if _, err := Write(files, host, out); err == nil {
				t.Fatal("binding leaked into the next build")
			}
		})
	}
}

func BenchmarkWrite(b *testing.B) {
	files := memfs.FS{"main.xgo": []byte("n := 42; _ = n")}
	host := ispx.NewReleaseHost()
	out := Outputs{Image: filepath.Join(b.TempDir(), ispx.BytecodeFile)}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Write(files, host, out); err != nil {
			b.Fatal(err)
		}
	}
}
