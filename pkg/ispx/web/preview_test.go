package web

import (
	"flag"
	"io"
	"strings"
	"testing"
	"time"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func waitBinding(started chan<- struct{}, release <-chan struct{}) compiler.Option {
	return compiler.WithBindings(func(b ixgo2.Bindings) {
		b["wait"] = func() { close(started); <-release }
	})
}

func waitForStart(t *testing.T, run func() (int, error), started <-chan struct{}) <-chan error {
	t.Helper()
	finished := make(chan error, 1)
	go func() { _, err := run(); finished <- err }()
	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("entry returned before wait: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("entry did not start")
	}
	return finished
}

func TestRepeatedWebProjectFlags(t *testing.T) {
	host := flag.CommandLine
	var fullscreen bool
	args := []string{"-f"}
	s := &session{load: compiler.New(compiler.WithBindings(func(b ixgo2.Bindings) {
		b["readFlags"] = func() {
			f := flag.Bool("f", false, "full screen")
			if err := flag.CommandLine.Parse(args); err != nil {
				t.Error(err)
			}
			fullscreen = *f
		}
	})).Compile}
	if err := s.build(map[string][]byte{"main.xgo": []byte("readFlags()")}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if code, err := s.run(); err != nil || code != 0 {
			t.Fatalf("run: exit %d, error %v", code, err)
		}
		if fullscreen != want || flag.CommandLine != host {
			t.Fatalf("fullscreen=%v, want %v and restored host flags", fullscreen, want)
		}
		args = nil
	}
}

func TestPreviewRebuild(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var stale ixgo2.HostCallback
	var calls, instances int
	s := &session{
		requestExit: func(code int64) {
			if code != 0 {
				t.Errorf("exit code %d", code)
			}
			close(release)
		},
		load: compiler.New(waitBinding(started, release), compiler.WithBindings(func(b ixgo2.Bindings) {
			b["advance"] = func() { calls++ }
			b["save"] = ixgo2.HostFunc[func(func())](func(f ixgo2.CallFrame) { stale = f.Callback(0) })
		})).Compile,
	}
	if err := s.build(map[string][]byte{"main.xgo": []byte("save(func(){advance()}); wait()")}); err != nil {
		t.Fatal(err)
	}
	finished := waitForStart(t, s.run, started)
	if _, err := s.run(); err == nil {
		t.Fatal("allowed overlapping games")
	}
	rebuild := func() {
		t.Helper()
		if err := s.build(map[string][]byte{"main.xgo": []byte("advance()"), "assets/index.json": []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	rebuild()
	if stale == nil {
		t.Fatal("callback was not registered")
	}
	stale()
	if calls != 0 {
		t.Fatal("retained callback still runs after rebuild")
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	dir, err := spxfs.Open("assets")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	data, err := dir.Open("index.json")
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	if got, err := io.ReadAll(data); err != nil || string(got) != "{}" {
		t.Fatalf("assets %q: %v", got, err)
	}
	s.program.OnInstance = func(*ixgo2.Instance) { instances++ }
	for i := 0; i < 2; i++ {
		if code, err := s.run(); code != 0 || err != nil {
			t.Fatalf("run %d: %d, %v", i, code, err)
		}
	}
	if calls != 2 || instances != 2 {
		t.Fatalf("edited runs: %d calls, %d instance hooks", calls, instances)
	}
	reject := func(files map[string][]byte, want string) {
		t.Helper()
		err := s.build(files)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("build error = %v, want %q", err, want)
		}
		if _, err := s.run(); err == nil {
			t.Fatal("ran stale game")
		}
	}
	// An asset-only edit must still be checked when the compiler reuses the program.
	reject(map[string][]byte{
		"main.xgo":                    []byte("advance()"),
		"assets/demo.json":            nil,
		"assets/demo.json/index.json": nil,
	}, "assets/demo.json")
	rebuild()
	reject(map[string][]byte{"main.xgo": []byte("missing()")}, "missing")
	rebuild()
	s.load = func(map[string][]byte) (*ispx.Program, error) { panic("bad compiler") }
	reject(nil, "bad compiler")
	for _, p := range []*ispx.Program{nil, {}} {
		s.load = func(map[string][]byte) (*ispx.Program, error) { return p, nil }
		reject(nil, "loader returned no program")
	}
}

func TestPreviewShutdown(t *testing.T) {
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := Init(nil); err == nil {
		t.Fatal("accepted a nil loader")
	}
	if err := Build(nil); err == nil {
		t.Fatal("built before initialization")
	}
	started, release := make(chan struct{}), make(chan struct{})
	original := preview.requestExit
	preview.requestExit = func(int64) { close(release) }
	t.Cleanup(func() { preview = session{requestExit: original} })
	if err := Init(compiler.New(waitBinding(started, release)).Compile); err != nil {
		t.Fatal(err)
	}
	if err := Init(Bytecode()); err == nil {
		t.Fatal("accepted a second loader")
	}
	if err := Build(map[string][]byte{"main.xgo": []byte("wait()")}); err != nil {
		t.Fatal(err)
	}
	finished := waitForStart(t, Run, started)
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeRebuild(t *testing.T) {
	files := map[string][]byte{"main.xgo": []byte("report(42)")}
	p, err := compiler.Compile(files, compiler.WithBindings(func(b ixgo2.Bindings) {
		b["report"] = func(int) { t.Fatal("called compiler binding") }
	}))
	if err != nil {
		t.Fatal(err)
	}
	image, err := compiler.MarshalBytecode(p)
	if err != nil {
		t.Fatal(err)
	}
	var result int
	original := preview.requestExit
	t.Cleanup(func() { preview = session{requestExit: original} })
	if err := Init(Bytecode(func(b ixgo2.Bindings) { b["report"] = func(n int) { result = n } })); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []map[string][]byte{
		{"program.ixb": image, "program.ixb/child": nil},
		files,
		{"program.ixb": []byte("bad image")},
	} {
		if err := Build(map[string][]byte{"program.ixb": image}); err != nil {
			t.Fatal(err)
		}
		result = 0
		if code, err := Run(); err != nil || code != 0 || result != 42 {
			t.Fatalf("run: exit %d, result %d, error %v", code, result, err)
		}
		if err := Build(invalid); err == nil {
			t.Fatal("accepted invalid project")
		}
		if _, err := Run(); err == nil {
			t.Fatal("restarted stale program")
		}
	}
}

func TestPreviewKeepsLoaderSettings(t *testing.T) {
	p, err := compiler.Compile(map[string][]byte{"main.xgo": []byte(`import "os"
if os.Getenv("NAME")!="local" { panic("wrong environment") }`)})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	p.AfterMethod = func(string) { calls++ }
	p.InstanceConfig.Env = map[string]string{"NAME": "local"}
	s := session{load: func(map[string][]byte) (*ispx.Program, error) { return p, nil }}
	for range 2 {
		if err := s.build(nil); err != nil {
			t.Fatal(err)
		}
		if s.program == p || p.InstanceConfig.Getenv != nil || p.OnInstance != nil || p.AfterMethod == nil {
			t.Fatal("loader-owned configuration was changed")
		}
		if code, err := s.run(); code != 0 || err != nil {
			t.Fatal(code, err)
		}
	}
	if calls == 0 {
		t.Fatal("lost observer")
	}
}

func TestPreviewAbortsFailedStart(t *testing.T) {
	host := flag.CommandLine
	var saved ixgo2.HostCallback
	calls := 0
	s := session{load: compiler.New(compiler.WithBindings(func(b ixgo2.Bindings) {
		b["save"] = ixgo2.HostFunc[func(func())](func(f ixgo2.CallFrame) { saved = f.Callback(0) })
		b["mark"] = func() { calls++ }
	})).Compile}
	if err := s.build(map[string][]byte{"main.xgo": []byte(`func init(){save(func(){mark()}); panic("init")}; func main(){}`)}); err != nil {
		t.Fatal(err)
	}
	if code, err := s.run(); err == nil || code != 2 || saved == nil || s.runningLocked() {
		t.Fatal("startup failed to clean up", code, err)
	}
	if flag.CommandLine != host {
		t.Fatal("failed session did not restore host flags")
	}
	saved()
	if calls != 0 {
		t.Fatal("failed session kept a live callback")
	}
}
