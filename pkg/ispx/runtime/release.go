package runtime

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"

	hostgen "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Registration installs host implementations in a project's private bindings.
type Registration = func(ixgo2.Bindings)

// Keep the factory out of package initialization so the linker can drop
// publication code and contracts from the source preview.
var bytecodeHost struct {
	once sync.Once
	base ixgo2.PublicationHost
}

// Open checks the release sidecar and assets when present. Older projects
// containing just program.ixb still load without opening any source files.
func Open(dir fs.FS, register ...Registration) (*Program, error) {
	return (ReleaseHost{Registrations: register}).open(dir, true)
}

// LoadBytecode links a trusted precompiled project. Registrations
// add host implementations for imports resolved by the offline compiler.
func LoadBytecode(image []byte, register ...Registration) (*Program, error) {
	return (ReleaseHost{Registrations: register}).LoadBytecode(image)
}

// LoadBytecode links a trusted precompiled project with this release host.
// It accepts generated extension specs as well as legacy registrations.
func (h ReleaseHost) LoadBytecode(image []byte) (*Program, error) {
	host, err := h.publication(nil)
	if err != nil {
		return nil, err
	}
	code, err := host.Options.LoadBytecode(image, host.Bindings)
	if err != nil {
		return nil, err
	}
	return &Program{Code: code}, nil
}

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
	// Extensions lists module paths recorded in a release sidecar. When it is
	// empty, paths are derived from ExtensionSpecs.
	Extensions []string
	// ExtensionSpecs are generated, checked registration units. They supply
	// bindings, contracts and scoped exits without handwritten glue.
	ExtensionSpecs []ixgo2.ExtensionSpec
	// Registrations and Contracts keep the legacy manual integration path.
	Registrations []Registration
	Contracts     func() map[string]string
}

func (h ReleaseHost) publication(entries []string) (ixgo2.PublicationHost, error) {
	bytecodeHost.once.Do(func() { bytecodeHost.base = hostgen.NewHost() })
	host := bytecodeHost.base
	if len(h.ExtensionSpecs) != 0 {
		var err error
		host, err = host.WithExtensions(h.ExtensionSpecs...)
		if err != nil {
			return ixgo2.PublicationHost{}, err
		}
	}
	if len(h.Registrations) != 0 {
		host.Bindings = host.Bindings.Clone()
	}
	for _, add := range h.Registrations {
		if add == nil {
			return ixgo2.PublicationHost{}, errors.New("ispx: nil binding registration")
		}
		add(host.Bindings)
	}
	host.Entries = entries
	if h.Contracts != nil {
		contracts := h.Contracts()
		if len(contracts) != 0 {
			host.Contracts = maps.Clone(host.Contracts)
			if host.Contracts == nil {
				host.Contracts = make(map[string]string, len(contracts))
			}
			for name, revision := range contracts {
				host.Contracts[name] = revision
			}
		}
	}
	return host, nil
}

func (h ReleaseHost) extensionPaths() []string {
	paths := slices.Clone(h.Extensions)
	for _, spec := range h.ExtensionSpecs {
		if spec.PackagePath != "" && !slices.Contains(paths, spec.PackagePath) {
			paths = append(paths, spec.PackagePath)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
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
		// The decoded map is private to this load. Consume each entry once
		// instead of keeping a second inventory of the same files.
		err := walkAssets(dir, func(name, digest string) error {
			if m.Assets[name] != digest {
				return fmt.Errorf("ispx: unexpected or changed asset %q", name)
			}
			delete(m.Assets, name)
			return nil
		})
		if err != nil {
			return nil, err
		}
		for name := range m.Assets {
			return nil, fmt.Errorf("ispx: missing asset %q", name)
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
	var digest [sha256.Size]byte
	_, err := hex.Decode(digest[:], []byte(s))
	return err == nil
}

func (m Release) validate(h ReleaseHost) error {
	if name := cmp.Or(h.Name, "spx"); name != m.Host {
		return fmt.Errorf("ispx: release requires host %q, got %q", m.Host, name)
	}
	paths := h.extensionPaths()
	if len(m.Extensions) != len(paths) {
		return errors.New("ispx: incompatible release extensions")
	}
	for _, path := range paths {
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
		return h.LoadBytecode(data)
	}
	if err != nil {
		return nil, err
	}
	return h.load(data, sidecar, dir)
}

// AssetDigests inventories the visible regular files staged by the Web runner.
func AssetDigests(dir fs.FS) (map[string]string, error) {
	result := map[string]string{}
	err := walkAssets(dir, func(name, digest string) error { result[name] = digest; return nil })
	return result, err
}

func walkAssets(dir fs.FS, visit func(string, string) error) error {
	// Expose only Read so a file's WriteTo cannot allocate a fresh buffer.
	type stream struct {
		io.Reader
		buf []byte
		h   hash.Hash
	}
	var src *stream
	return fs.WalkDir(dir, "assets", func(name string, d fs.DirEntry, err error) error {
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
		if src == nil {
			src = &stream{buf: make([]byte, 32<<10), h: sha256.New()}
		}
		src.Reader = f
		src.h.Reset()
		if _, err := io.CopyBuffer(src.h, src, src.buf); err != nil {
			return err
		}
		return visit(name, hex.EncodeToString(src.h.Sum(src.buf[:0])))
	})
}
