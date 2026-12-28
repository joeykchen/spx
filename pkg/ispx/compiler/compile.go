// Package compiler compiles SPX or XGo source projects into reusable runtime programs.
package compiler

import (
	"io/fs"

	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

// NewHost returns independent bindings and declarations for low-level XGo use.
// Most callers should use Compile with WithExtensions instead.
func NewHost() xgo.Host {
	return hostgen.NewHost()
}

// Option configures a private host before the project is compiled.
type Option = xgo.Option

// WithBindings installs host implementations. Use [WithExtensions] for
// libraries that also need package declarations and an implicit import.
func WithBindings(register ispx.Registration) Option {
	return xgo.WithBindings(register)
}

// WithExtensions installs generated packages in the game and its sprites.
// Plain XGo files can import them explicitly.
func WithExtensions(specs ...xgo.ExtensionSpec) Option {
	return hostgen.WithExtensions(specs...)
}

// ProjectExtensions selects the source and player settings from one list
// of extensions generated with ixgo2gen ext -runtime.
func ProjectExtensions(extensions ...xgo.ProjectExtension) (Option, ispx.ReleaseHost) {
	opt, specs := hostgen.ProjectExtensions(extensions...)
	return opt, ispx.NewReleaseHost(specs...)
}

var source = xgo.Builder[*ispx.Program]{
	NewHost: hostgen.NewHost,
	Check:   hostgen.CheckEntry,
	Wrap:    ispx.NewProgram,
}

// ReadFiles selects entry files using the default project and class rules.
func ReadFiles(dir fs.FS) (map[string][]byte, error) { return source.ReadFiles(dir) }

// Open configures the host before discovering and compiling project files.
func Open(dir fs.FS, opts ...Option) (*ispx.Program, error) {
	return source.Open(dir, opts...)
}

// Compile translates a project without starting the engine.
func Compile(files map[string][]byte, opts ...Option) (*ispx.Program, error) {
	return source.Compile(files, opts...)
}

// New creates a serial editing session. Asset-only edits reuse the last
// successful program and its hooks. A failed compilation clears the cache.
func New(opts ...Option) *xgo.Editor[*ispx.Program] {
	return source.NewEditor(opts...)
}

// MarshalBytecode saves a published project. Both games and plain programs
// retain their launch entry. Games can also be instantiated by the host.
func MarshalBytecode(p *ispx.Program) ([]byte, error) {
	return hostgen.MarshalBytecode(p.Code)
}

// OpenForRelease fingerprints exactly the source files and API archive used
// by the configured compiler. It does not reread the project after compilation.
func OpenForRelease(dir fs.FS, m *ispx.Release, opts ...Option) (*ispx.Program, error) {
	if m == nil {
		return nil, fs.ErrInvalid
	}
	p, inputs, err := source.OpenForRelease(dir, opts...)
	if err == nil {
		m.SourceSHA256, m.APISHA256 = inputs.SourceSHA256, inputs.APISHA256
	}
	return p, err
}
