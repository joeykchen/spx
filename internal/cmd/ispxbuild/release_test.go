package ispxbuild

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func TestReleasePreflight(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	const script = "func init(){ report(1) }\nfunc main(){ report(2) }"
	write("main.xgo", script)
	write("assets/frame.bin", "abc")
	write("assets/.hidden", "ignored")
	out := outputs{
		image:    filepath.Join(dir, "program.ixb"),
		manifest: filepath.Join(dir, "program.ixb.json"),
		plan:     filepath.Join(dir, "plan.json"),
		tags:     "ixgo2_noreflect,ixgo2_nomemo",
	}
	version := "forward"
	var calls []int
	host := ispx.ReleaseHost{
		Name: "test", Extensions: []string{"test/plugin"},
		Registrations: []ispx.Registration{func(b ixgo2.Bindings) { b["report"] = func(n int) { calls = append(calls, n) } }},
		Contracts:     func() map[string]string { return map[string]string{"report": version} },
	}
	publish := func() ispx.Release {
		t.Helper()
		if err := out.build(dir, host, compiler.WithBindings(host.Registrations[0])); err != nil {
			t.Fatal(err)
		}
		var m ispx.Release
		raw, err := os.ReadFile(out.manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := publish()
	if len(m.Assets) != 1 || len(m.Assets["assets/frame.bin"]) != 64 {
		t.Fatalf("unexpected assets: %v", m.Assets)
	}
	if m.Extensions["test/plugin"] == "" || strings.Join(m.Tags, ",") != out.tags {
		t.Fatalf("extensions %v, tags %v", m.Extensions, m.Tags)
	}
	if m.Image.Target != "js/wasm" || !slices.Equal(m.Image.Entries, []string{"main"}) {
		t.Fatalf("unexpected image: %+v", m.Image)
	}
	root := os.DirFS(dir)
	reject := func(h ispx.ReleaseHost, hint string) {
		t.Helper()
		if p, err := h.Open(root); p != nil || err == nil || !strings.Contains(err.Error(), hint) {
			t.Fatalf("program %p, error %v, want %q", p, err, hint)
		}
	}
	reject(ispx.ReleaseHost{}, "host")
	if _, err := ispx.Open(root); err == nil {
		t.Fatal("default desktop loader skipped release verification")
	}
	version = "unwrap"
	reject(host, "report")
	version = "forward"
	write("assets/extra.bin", "unexpected")
	reject(host, "extra.bin")
	for _, name := range []string{"extra.bin", "frame.bin"} {
		if err := os.Remove(filepath.Join(dir, "assets", name)); err != nil {
			t.Fatal(err)
		}
	}
	reject(host, "frame.bin")
	write("assets/frame.bin", "changed")
	reject(host, "asset")
	changed := publish()
	if changed.SourceSHA256 != m.SourceSHA256 || changed.Assets["assets/frame.bin"] == m.Assets["assets/frame.bin"] {
		t.Fatal("asset-only edit lost")
	}
	write("main.xgo", script+"\n// new source")
	if publish().SourceSHA256 == m.SourceSHA256 {
		t.Fatal("source edit lost")
	}
	p, err := host.Open(root)
	if err != nil || len(calls) != 0 {
		t.Fatal(err, calls)
	}
	if code, err := p.RunMain(); err != nil || code != 0 || !slices.Equal(calls, []int{1, 2}) {
		t.Fatal(code, err, calls)
	}
	for _, conflict := range []string{"main.xgo", "assets/frame.bin", "plan.json", "program.ixb"} {
		bad := out
		bad.manifest = filepath.Join(dir, conflict)
		if err := bad.build(dir, host, compiler.WithBindings(host.Registrations[0])); err == nil {
			t.Fatalf("overwrote %q", conflict)
		}
	}
}
