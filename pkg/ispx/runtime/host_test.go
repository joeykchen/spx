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
	specKey := "example.org/spec.Read"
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
		_, bound := host.Bindings[key]
		contract := host.Contract(key) == "v1"
		_, specBound := host.Bindings[specKey]
		wantSpec := len(h.ExtensionSpecs) != 0
		if bound != (h.Contracts != nil) || contract != (h.Contracts != nil) || specBound != wantSpec || wantSpec && host.Contract(specKey) != "v2" {
			t.Fatalf("extension present %v, binding %v, contract %v, spec binding %v, spec contract %q", h.Contracts != nil, bound, contract, specBound, host.Contract(specKey))
		}
	}
	if _, err := (ReleaseHost{Registrations: []Registration{nil}}).publication(nil); err == nil {
		t.Fatal("nil registration accepted")
	}
	if _, err := (ReleaseHost{ExtensionSpecs: []ixgo2.ExtensionSpec{{PackagePath: "example.org/nil"}}}).publication(nil); err == nil {
		t.Fatal("nil extension spec accepted")
	}
}
