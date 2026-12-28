/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package project

import "flag"

// CommandLine holds the options for one project load.
type CommandLine struct {
	*flag.FlagSet
	Verbose  bool
	ShowHelp bool
}

// ParseCommandLineFlags shares the host's option values, never its flag
// registry. Project options take precedence for this invocation. A nil host
// selects only project options.
func ParseCommandLineFlags(host *flag.FlagSet, args []string, conf *Config) (*CommandLine, error) {
	fs := &CommandLine{FlagSet: flag.NewFlagSet("spx", flag.ContinueOnError)}
	if conf.DontParseFlags {
		return fs, nil
	}

	fs.BoolVar(&fs.Verbose, "v", false, "print verbose information")
	fs.BoolVar(&fs.ShowHelp, "h", false, "show help information")
	shortFullscreen := fs.Bool("f", false, "full screen")
	fullscreen := fs.Bool("fullscreen", false, "full screen")

	fs.String("controller", "", "controller's name")
	fs.Bool("servermode", false, "server mode")
	fs.String("serveraddr", "", "server address")
	fs.Bool("nomap", false, "server mode")
	fs.Bool("debugweb", false, "server mode")
	fs.String("write-movie", "", "movie mode")

	fs.String("path", "", "gdspx project path")
	fs.Bool("e", false, "editor mode")
	fs.Bool("headless", false, "Headless Mode")
	fs.Bool("remote-debug", false, "remote Debug Mode")
	fs.Bool("no-header", false, "disable engine's header output")

	if host != nil {
		fs.SetOutput(host.Output())
		host.VisitAll(func(f *flag.Flag) {
			if fs.Lookup(f.Name) == nil {
				fs.Var(f.Value, f.Name, f.Usage)
			}
		})
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	conf.FullScreen = conf.FullScreen || *shortFullscreen || *fullscreen
	return fs, nil
}
