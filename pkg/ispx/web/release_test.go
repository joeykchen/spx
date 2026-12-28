package web

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

func TestPublished(t *testing.T) {
	p, err := compiler.Compile(map[string][]byte{"main.spx": []byte("println 42")})
	if err != nil {
		t.Fatal(err)
	}
	data, err := compiler.MarshalBytecode(p)
	if err != nil {
		t.Fatal(err)
	}
	host := ispx.ReleaseHost{}
	_, image, err := host.Runtime().Inspect(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(image.Imports) == 0 || image.Imports[0].Contract == 0 {
		t.Fatal("missing adapter contract")
	}
	hash := strings.Repeat("0", 64)
	m := ispx.Release{
		Host: "spx", Image: image, APISHA256: hash, SourceSHA256: hash,
		Assets: map[string]string{}, Extensions: map[string]string{},
		Tags:  []string{"ixgo2_noreflect"},
		Tools: map[string]string{"ixgo2": "v1", "ixgo2gen": "v1", "xgo": "v1", "go": "v1", "engine": "v1", "spx": "v1"},
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	req := image.Imports[0]
	host.Contracts = map[string]uint64{req.Name: req.Contract}
	load := Published(host)
	host.Contracts[req.Name]++
	if _, err := host.Load(data, raw); err == nil {
		t.Fatal("contract mutation must invalidate a new load")
	}

	if _, err := load(map[string][]byte{"program.ixb": data}); err != nil {
		t.Fatal(err)
	}
	releaseSHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	t.Cleanup(func() { releaseSHA256 = "" })
	for _, files := range []map[string][]byte{
		{"program.ixb": data},
		{"program.ixb.json": raw},
		{"program.ixb": data, "program.ixb.json": append(raw, ' ')},
		{"program.ixb": data[:len(data)-1], "program.ixb.json": raw},
	} {
		if p, err := load(files); p != nil || err == nil {
			t.Fatal("accepted incomplete or mixed release")
		}
	}
	files := map[string][]byte{"program.ixb": data, "program.ixb.json": raw, "assets/index.json": {}}
	if _, err := load(files); err != nil || len(files) != 1 {
		t.Fatal(err, len(files))
	}
	delete(host.Contracts, req.Name)
	m.Image.Entries = []string{"main"}
	raw, _ = json.Marshal(m)
	if _, err := host.Load(data, raw); err == nil {
		t.Fatal("accepted missing game entry")
	}
}
