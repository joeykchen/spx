package ispxbuild

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func TestBuildPlan(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "main.xgo")
	out, plan := filepath.Join(dir, "program.ixb"), filepath.Join(dir, "plan.json")
	const script = "func unused() {}\nfunc init() { report(1) }\nfunc main() { report(2) }"
	if err := os.WriteFile(src, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	bind := func(b ixgo2.Bindings) {
		b["report"] = func(int) { t.Fatal("compiler executed script") }
	}
	links := 0
	register := func(b ixgo2.Bindings) {
		links++
		bind(b)
	}
	// Omitting a report must not let a compiler-only binding escape to the player.
	if err := (outputs{image: out}).build(dir, ispx.NewReleaseHost(), compiler.WithBindings(bind)); err == nil {
		t.Fatal("built a standalone image for an incompatible host")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("wrote image before validating host: %v", err)
	}
	for i, path := range []string{"", plan} {
		host := ispx.NewReleaseHost()
		host.Spec.Name = "test"
		host.Registrations = []ispx.Registration{register}
		if err := (outputs{image: out, plan: path}).build(dir, host, compiler.WithBindings(bind)); err != nil {
			t.Fatal(err)
		}
		if links != i+1 {
			t.Fatalf("plan %q: linked %d times", path, links)
		}
	}
	p, err := ispx.Open(os.DirFS(dir), bind)
	if err != nil {
		t.Fatal(err)
	}
	want, err := ixgo2.SnapshotPlan(p.Code, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	var got ixgo2.PlanSnapshot
	if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(&got, want) {
		t.Fatalf("plan does not match published image: %v", err)
	}
}

func TestOutputConflicts(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "main.xgo")
	const script = "println 42"
	if err := os.WriteFile(src, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "program.ixb")
	for _, paths := range [][2]string{{out, out}, {out, src}, {src, ""}} {
		if err := (outputs{image: paths[0], plan: paths[1]}).build(dir, ispx.NewReleaseHost()); err == nil {
			t.Fatalf("allowed conflicting outputs %q", paths)
		}
	}
	if data, err := os.ReadFile(src); err != nil || string(data) != script {
		t.Fatal("overwrote source", err)
	}
}
