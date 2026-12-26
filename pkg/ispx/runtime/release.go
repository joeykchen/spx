package runtime

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"

	hostgen "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Release is the program.ixb.json sidecar. Tool and archive versions provide
// provenance. The linker checks the actual dependencies of the published code.
type Release struct {
	Image        ixgo2.Manifest    `json:"image"`
	Host         string            `json:"host"`
	Tools        map[string]string `json:"tools"`
	Tags         []string          `json:"buildTags"`
	Extensions   map[string]string `json:"extensions"`
	SourceSHA256 string            `json:"sourceSHA256"`
	APISHA256    string            `json:"apiSHA256"`
	Assets       map[string]string `json:"assets"`
}

// ReleaseHost pairs runtime bindings and generated adapter revisions.
// The zero value selects the base SPX host.
type ReleaseHost struct {
	Name string
	// Extensions lists module paths. Registrations and Contracts supply
	// their runtime adapters and revisions without importing source tooling.
	Extensions    []string
	Registrations []Registration
	Contracts     func() map[string]string
}

var bindingContracts = sync.OnceValue(hostgen.BindingContracts)

func (h ReleaseHost) publication(entries []string) (ixgo2.PublicationHost, error) {
	host, err := linkHost(h.Registrations)
	if err != nil {
		return host, err
	}
	host.Target = "js/wasm"
	host.Entries = entries
	host.Contracts = bindingContracts()
	if h.Contracts != nil {
		host.Contracts = maps.Clone(host.Contracts)
		maps.Copy(host.Contracts, h.Contracts())
	}
	return host, nil
}

// Inspect links the final image once for both publication and optional plan export.
func (h ReleaseHost) Inspect(data []byte, entries []string) (*ixgo2.Program, ixgo2.Manifest, error) {
	host, err := h.publication(entries)
	if err != nil {
		return nil, ixgo2.Manifest{}, err
	}
	return host.Inspect(data)
}

// Load checks the sidecar and links without executing init. The Web runner
// verifies assets in JavaScript before handing the image to Wasm.
func (h ReleaseHost) Load(data, sidecar []byte) (*Program, error) {
	return h.load(data, sidecar, nil)
}

func (h ReleaseHost) load(data, sidecar []byte, dir fs.FS) (*Program, error) {
	var m Release
	if err := json.Unmarshal(sidecar, &m); err != nil {
		return nil, fmt.Errorf("program.ixb.json: %w", err)
	}
	if err := m.validate(h); err != nil {
		return nil, err
	}
	if dir != nil {
		assets, err := AssetDigests(dir)
		if err != nil {
			return nil, err
		}
		for name, hash := range m.Assets {
			if assets[name] != hash {
				return nil, fmt.Errorf("ispx: missing or changed asset %q", name)
			}
		}
		if len(assets) != len(m.Assets) {
			return nil, errors.New("ispx: unexpected release assets")
		}
	}
	host, err := h.publication(m.Image.Entries)
	if err != nil {
		return nil, err
	}
	code, err := host.Load(data, m.Image)
	if err != nil {
		return nil, err
	}
	p := &Program{Code: code}
	entries := p.EntryPoints()
	slices.Sort(entries)
	if !slices.Equal(entries, m.Image.Entries) {
		return nil, errors.New("ispx: incomplete launch entry set")
	}
	return p, nil
}

func validDigest(s string) bool {
	if len(s) != 2*sha256.Size {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (m Release) validate(h ReleaseHost) error {
	if name := cmp.Or(h.Name, "spx"); name != m.Host {
		return fmt.Errorf("ispx: release requires host %q, got %q", m.Host, name)
	}
	if len(m.Extensions) != len(h.Extensions) {
		return errors.New("ispx: incompatible release extensions")
	}
	for _, path := range h.Extensions {
		if m.Extensions[path] == "" {
			return fmt.Errorf("ispx: missing release extension %q", path)
		}
	}
	if !validDigest(m.SourceSHA256) || !validDigest(m.APISHA256) || m.Assets == nil || m.Extensions == nil || m.Tags == nil {
		return errors.New("ispx: incomplete release metadata")
	}
	for _, tool := range []string{"go", "xgo", "ixgo2", "ixgo2gen", "engine", "spx"} {
		if m.Tools[tool] == "" {
			return fmt.Errorf("ispx: missing release version for %s", tool)
		}
	}
	for name, digest := range m.Assets {
		if !strings.HasPrefix(name, "assets/") || !fs.ValidPath(name) || !validDigest(digest) {
			return fmt.Errorf("ispx: invalid asset %q", name)
		}
	}
	return nil
}

// Open verifies both the program and its resource set before returning a program.
func (h ReleaseHost) Open(dir fs.FS) (*Program, error) {
	return h.open(dir, false)
}

func (h ReleaseHost) open(dir fs.FS, allowLegacy bool) (*Program, error) {
	if dir == nil {
		return nil, fs.ErrInvalid
	}
	data, err := fs.ReadFile(dir, "program.ixb")
	if err != nil {
		return nil, err
	}
	sidecar, err := fs.ReadFile(dir, "program.ixb.json")
	if allowLegacy && errors.Is(err, fs.ErrNotExist) {
		return LoadBytecode(data, h.Registrations...)
	}
	if err != nil {
		return nil, err
	}
	return h.load(data, sidecar, dir)
}

// AssetDigests inventories the visible regular files staged by the Web runner.
func AssetDigests(dir fs.FS) (map[string]string, error) {
	result := map[string]string{}
	err := fs.WalkDir(dir, "assets", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if name == "assets" && d == nil && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if name == "assets" && !d.IsDir() {
			return fmt.Errorf("ispx: invalid asset path %q", name)
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		f, err := dir.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		result[name] = fmt.Sprintf("%x", h.Sum(nil))
		return nil
	})
	return result, err
}
