package ispx_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/pkg/ispx"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	"github.com/goplus/spx/v4/pkg/ispx/publish"
	"github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

func TestRunProject(t *testing.T) {
	dir := fstest.MapFS{
		"main.xgo":    {Data: []byte("import \"os\"\nfunc init(){os.Exit(23)}\nfunc main(){panic(1)}")},
		"assets/name": {Data: []byte("source")},
	}
	check := func(want string) {
		t.Helper()
		d, err := spxfs.Open("assets")
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		f, err := d.Open("name")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil || string(data) != want {
			t.Fatal(string(data), err)
		}
	}
	run := func(dir fs.FS, want string) {
		t.Helper()
		if code, err := ispx.Run(dir); err != nil || code != 23 {
			t.Fatal(code, err)
		}
		check(want)
	}
	run(dir, "source")
	p, err := ispx.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := compiler.MarshalBytecode(p)
	if err != nil {
		t.Fatal(err)
	}
	game := fstest.MapFS{
		"main.xgo":    {Data: []byte("not valid XGo")},
		"program.ixb": {Data: data},
		"assets/name": {Data: []byte("image")},
	}
	run(game, "image")
	if p, err := runtime.Open(game); err != nil || p == nil {
		t.Fatalf("player failed to load a standalone image: %v", err)
	}
	opts, host, err := compiler.ProjectExtensions()
	if err != nil || len(opts) != 0 || len(host.Extensions) != 0 {
		t.Fatalf("empty selection returned %d options, %d extensions, %v", len(opts), len(host.Extensions), err)
	}
	if p, err := host.Open(game); p != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected a missing manifest, got %p, %v", p, err)
	}
	// A broken manifest must prevent loading even a valid standalone image.
	game[runtime.ManifestFile] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("missing.json")}
	if p, err := runtime.Open(game); err == nil || p != nil {
		t.Fatal("player ignored a broken sidecar")
	}
	if p, err := ispx.Open(game); err == nil || p != nil {
		t.Fatal("project loader ignored a broken sidecar")
	}
	broken := fstest.MapFS{"main.xgo": dir["main.xgo"], "assets/name": dir["assets/name"]}
	for _, tc := range []struct{ image, manifest []byte }{
		{data, []byte("bad")}, {nil, []byte("{}")}, {[]byte("bad"), nil},
	} {
		delete(broken, "program.ixb")
		delete(broken, "program.ixb.json")
		if tc.image != nil {
			broken["program.ixb"] = &fstest.MapFile{Data: tc.image}
		}
		if tc.manifest != nil {
			broken["program.ixb.json"] = &fstest.MapFile{Data: tc.manifest}
		}
		if code, err := ispx.Run(broken); err == nil || code != 2 {
			t.Fatalf("ran broken release: %d, %v", code, err)
		}
		check("image")
	}
	if _, err := ispx.Open(nil); !errors.Is(err, fs.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestProjectExtension(t *testing.T) {
	const path = "example.org/score"
	const key = path + ".Value"
	adapter := func(value int) any {
		return ixgo2.HostFunc[func() int](func(f ixgo2.CallFrame) { f.SetInt(0, value) })
	}
	pair := compiler.ProjectExtension{
		Source: xgo.ExtensionSpec{
			PackagePath: path, Declarations: "package score\nfunc Value() int",
			Bindings: func() ixgo2.Bindings { return ixgo2.Bindings{key: adapter(41)} },
		},
		Runtime: ixgo2.ExtensionSpec{
			PackagePath: path,
			Bindings:    func() ixgo2.Bindings { return ixgo2.Bindings{key: adapter(42)} },
		},
	}.As("extra")
	check := func(dir fs.FS, want int) {
		t.Helper()
		p, err := ispx.Open(dir, pair)
		if err != nil {
			t.Fatal(err)
		}
		game, err := p.Instantiate()
		if err != nil {
			t.Fatal(err)
		}
		game.MainEntry()
		if got := *game.XGoFieldPtr("score").(*int); got != want {
			t.Fatalf("score = %d, want %d", got, want)
		}
	}
	src := fstest.MapFS{"main.spx": {Data: []byte("var score int\nscore = extra.value()")}}
	check(src, 41)
	opts, host, err := compiler.ProjectExtensions(pair)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	out := xgo.ReleaseDir(dest)
	if _, err := publish.Write(src, host, out, opts...); err != nil {
		t.Fatal(err)
	}
	check(os.DirFS(dest), 42)
	if p, err := ispx.Open(os.DirFS(dest), pair, pair); err == nil || p != nil {
		t.Fatal("accepted duplicate extension")
	}
	data, err := os.ReadFile(out.Image)
	if err != nil {
		t.Fatal(err)
	}
	src[runtime.BytecodeFile] = &fstest.MapFile{Data: data}
	check(src, 42)
	src[runtime.ManifestFile] = &fstest.MapFile{Data: []byte("broken")}
	if code, err := ispx.Run(src, pair); err == nil || code != 2 {
		t.Fatal("ignored a broken manifest", code, err)
	}
	plain := fstest.MapFS{"main.xgo": {Data: []byte("import (\"os\"; \"example.org/score\")\nos.Exit(score.Value())")}}
	if code, err := ispx.Run(plain, pair); err != nil || code != 41 {
		t.Fatal(code, err)
	}
}

func TestOpenGame(t *testing.T) {
	p, err := ispx.Open(fstest.MapFS{
		"main.spx": {Data: []byte("var n int\nn+=40")},
		"Part.spx": {Data: []byte("n+=2")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		game, err := p.Instantiate()
		if err != nil {
			t.Fatal(err)
		}
		game.MainEntry()
		game.Original("Part").Main()
		if got := *game.XGoFieldPtr("n").(*int); got != 42 {
			t.Fatal(got)
		}
	}
}
