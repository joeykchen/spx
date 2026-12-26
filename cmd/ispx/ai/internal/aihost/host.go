// Package aihost shares the release profile between the offline publisher and Wasm.
package aihost

import (
	bindings "github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai/runtime"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

func Host() ispx.ReleaseHost {
	return ispx.ReleaseHost{
		Name: "spx-ai", Extensions: []string{bindings.PackagePath},
		Registrations: []ispx.Registration{bindings.RegisterBindings},
		Contracts:     bindings.BindingContracts,
	}
}
