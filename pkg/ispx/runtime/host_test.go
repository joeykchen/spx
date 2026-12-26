package runtime

import (
	"testing"

	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func TestPublicationIsolation(t *testing.T) {
	const key = "example.org/tools.Read"
	extension := ReleaseHost{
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
		want := h.Contracts != nil
		if bound != want || contract != want {
			t.Fatalf("extension present %v, binding %v, contract %v", want, bound, contract)
		}
	}
	if _, err := linkHost([]Registration{nil}); err == nil {
		t.Fatal("nil registration accepted")
	}
}
