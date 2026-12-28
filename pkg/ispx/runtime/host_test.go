package runtime

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"strings"
	"testing"
	"testing/fstest"

	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func TestAssetDigests(t *testing.T) {
	files := fstest.MapFS{
		"assets/empty":            {},
		"assets/models/large.bin": {Data: []byte(strings.Repeat("xyz", 32000))},
		"assets/tiny":             {Data: []byte("tail")},
	}
	want := map[string]string{}
	for name, f := range files {
		want[name] = fmt.Sprintf("%x", sha256.Sum256(f.Data))
	}
	files["assets/.hidden/a"] = &fstest.MapFile{}
	files["assets/.skip"] = &fstest.MapFile{}
	files["other.txt"] = &fstest.MapFile{}
	got, err := AssetDigests(files)
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("inventory %v: %v", got, err)
	}
}

func TestInvalidPublication(t *testing.T) {
	for _, tc := range []struct {
		adapters ixgo2.Adapters
		want     string
	}{
		{ixgo2.Adapters{ExtraPaths: []string{""}}, "empty extension path"},
		{ixgo2.Adapters{Registrations: []Registration{nil}}, "nil binding registration"},
		{ixgo2.Adapters{Extensions: []ixgo2.ExtensionSpec{{PackagePath: "example.org/nil"}}}, "no bindings"},
	} {
		if p, err := (ReleaseHost{Adapters: tc.adapters}).LoadBytecode(nil); p != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("LoadBytecode returned %v, %v; want %s", p, err, tc.want)
		}
	}
}
