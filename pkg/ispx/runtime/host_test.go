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

func TestPublicationIsolation(t *testing.T) {
	const key = "example.org/tools.Read"
	const specKey = "example.org/spec.Read"
	extension := ReleaseHost{
		ExtensionSpecs: []ixgo2.ExtensionSpec{{
			PackagePath: "example.org/spec",
			Bindings: func() ixgo2.Bindings {
				return ixgo2.Bindings{specKey: func() string { return "spec" }}
			},
			Contracts: func() map[string]string { return map[string]string{specKey: "v2"} },
		}},
		Registrations: []Registration{func(b ixgo2.Bindings) { b[key] = func() string { return "value" } }},
		Contracts:     func() map[string]string { return map[string]string{key: "v1"} },
	}
	for _, h := range []ReleaseHost{extension, {}} {
		host, err := h.publication([]string{"main"})
		if err != nil {
			t.Fatal(err)
		}
		if host.Target != "js/wasm" {
			t.Fatal(host.Target)
		}
		for name, revision := range map[string]string{key: "v1", specKey: "v2"} {
			_, bound := host.Bindings[name]
			want := h.Contracts != nil
			if !want {
				revision = ""
			}
			if bound != want || host.Contract(name) != revision {
				t.Fatalf("%s: bound %v, contract %q, want %v, %q", name, bound, host.Contract(name), want, revision)
			}
		}
	}
	if _, err := (ReleaseHost{Extensions: []string{""}}).publication(nil); err == nil {
		t.Fatal("empty extension path accepted")
	}
	if _, err := (ReleaseHost{Registrations: []Registration{nil}}).publication(nil); err == nil {
		t.Fatal("nil registration accepted")
	}
	if _, err := (ReleaseHost{ExtensionSpecs: []ixgo2.ExtensionSpec{{PackagePath: "example.org/nil"}}}).publication(nil); err == nil {
		t.Fatal("nil extension spec accepted")
	}
}
