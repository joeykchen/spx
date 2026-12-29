package ispx_test

import (
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/pkg/ispx"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	"github.com/goplus/spx/v4/pkg/ispx/runtime"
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
	if p, err := runtime.NewReleaseHost().Open(game); p != nil || !errors.Is(err, fs.ErrNotExist) {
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
