// Package runner prepares programs for the desktop and Web launchers.
package runner

import (
	"errors"
	"os"

	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

// Prepare gives the launcher a private configuration. A loader may return
// the same program across restarts and asset-only edits.
func Prepare(p *ispx.Program, err error) (*ispx.Program, error) {
	if err != nil {
		return nil, err
	}
	if p == nil || p.Code == nil {
		return nil, errors.New("ispx: loader returned no program")
	}
	next := *p
	cfg := &next.InstanceConfig
	if next.Getenv == nil && cfg.Getenv == nil && cfg.LookupEnv == nil && cfg.Env == nil {
		next.Getenv = os.Getenv
	}
	return &next, nil
}
