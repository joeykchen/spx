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
	got, err := NewReleaseHost().Spec.Resources.Digests(files)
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
		h := NewReleaseHost()
		h.Adapters = tc.adapters
		if p, err := h.LoadBytecode(nil); p != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("LoadBytecode returned %v, %v; want %s", p, err, tc.want)
		}
	}
}

func TestReleaseHostClone(t *testing.T) {
	base := NewReleaseHost(ixgo2.ExtensionSpec{PackagePath: "example.org/graphics"})
	base.Contracts = map[string]uint64{"draw": 7}
	base.ExtraPaths = []string{"example.org/manual"}
	base.Registrations = []Registration{func(ixgo2.Bindings) {}}
	copy := base.Clone()
	copy.Contracts["draw"] = 9
	copy.ExtraPaths[0] = "changed"
	copy.Extensions[0].PackagePath = "changed"
	copy.Registrations[0] = nil
	copy.Spec.Resources.Root = "other"
	copy.Spec.RequiredTools[0] = "other"
	if base.Contracts["draw"] != 7 || base.ExtraPaths[0] != "example.org/manual" ||
		base.Extensions[0].PackagePath != "example.org/graphics" || base.Registrations[0] == nil ||
		base.Spec.Resources.Root != "assets" || base.Spec.RequiredTools[0] != "go" {
		t.Fatal("editing a private player changed the release host")
	}
}
