package publish

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/internal/memfs"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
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
