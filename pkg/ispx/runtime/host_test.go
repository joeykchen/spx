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
		host ReleaseHost
		want string
	}{
		{ReleaseHost{Extensions: []string{""}}, "empty extension path"},
		{ReleaseHost{Registrations: []Registration{nil}}, "nil binding registration"},
		{ReleaseHost{ExtensionSpecs: []ixgo2.ExtensionSpec{{PackagePath: "example.org/nil"}}}, "no bindings"},
	} {
		if p, err := tc.host.LoadBytecode(nil); p != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("LoadBytecode returned %v, %v; want %s", p, err, tc.want)
		}
	}
}
