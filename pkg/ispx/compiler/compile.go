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

// ProjectExtension is the source and player pair returned by a generated extension.
type ProjectExtension = xgo.ProjectExtension

// ProjectExtensions selects the source and player settings from one list
// of extensions generated with ixgo2gen ext -runtime. Forward opts... to
// Open, Compile or New, including when no extensions are selected.
func ProjectExtensions(extensions ...ProjectExtension) ([]Option, ispx.ReleaseHost, error) {
	opts, specs, err := hostgen.ProjectExtensions(extensions...)
	if err != nil {
		return nil, ispx.ReleaseHost{}, err
	}
	// The selection already owns an independent player list.
	host := ispx.NewReleaseHost()
	host.Extensions = specs
	return opts, host, nil
}

var source = hostgen.NewBuilderFor(ispx.NewProgram)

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
