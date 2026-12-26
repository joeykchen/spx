// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package spxcli

import (
	"flag"
	"slices"
	"testing"
)

func TestRunProjectSelection(t *testing.T) {
	for _, args := range [][]string{
		{"game", "--quit-after", "42"},
		{"--spx", "checkout", "--quit-after", "42", "game"},
		{"--mode", "web", "--path", "game"},
	} {
		var opts Options
		flags := flag.NewFlagSet("spx", flag.ContinueOnError)
		opts.Bind(flags)
		if err := opts.Parse(flags, "run", args); err != nil || opts.Path != "game" {
			t.Errorf("global CLI run %q selected %q: %v", args, opts.Path, err)
		}
	}
	var opts Options
	flags := flag.NewFlagSet("spx", flag.ContinueOnError)
	opts.Bind(flags)
	tail, err := opts.ParseCommand(flags, "run", []string{"--headless", "game", "--", "--fixed-fps", "30"})
	if err != nil || opts.Path != "game" || !slices.Equal(tail, []string{"--fixed-fps", "30"}) {
		t.Fatalf("desktop selected %q, engine args %q: %v", opts.Path, tail, err)
	}
}
