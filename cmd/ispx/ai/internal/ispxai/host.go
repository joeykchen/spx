// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package ispxai

import "github.com/goplus/spx/v4/pkg/ispx/compiler"

//go:generate go run github.com/joeykchen/ixgo2/cmd/ixgo2gen -runtime -extension github.com/goplus/builder/tools/ai Player Break ErrTransportNotSet

// Extension gives the Web preview and offline compiler the same implicit AI import.
func Extension() compiler.Option {
	return compiler.WithCheckedExtension(RegisterChecked, "ai", PackagePath)
}
