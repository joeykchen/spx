// Package publish builds bytecode releases for the SPX player.
// Its build metadata is kept out of interactive source previews.
package publish

import (
	"io/fs"
	"maps"

	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

// Outputs names an image and its optional sidecar and execution plan.
type Outputs = xgo.Outputs

// Share the immutable base host and decoded API across publications.
var source = hostgen.NewBuilder()

// Write publishes the linked program and any requested release metadata.
// Only the publisher needs the source compiler.
func Write(dir fs.FS, host ispx.ReleaseHost, out Outputs, opts ...xgo.Option) (string, error) {
	if out.Manifest != "" {
		meta := release.DefaultReleaseMeta()
		tools := make(map[string]string, len(out.Tools)+2)
		maps.Copy(tools, out.Tools)
		tools["spx"], tools["engine"] = meta.SPXVersion, meta.Runtime.Version
		out.Tools = tools
	}
	return xgo.Write(source, dir, host, out, opts...)
}
