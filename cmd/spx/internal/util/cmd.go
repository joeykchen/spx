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

package util

import (
	"fmt"
	"os"
	"os/exec"
)

type CommandOptions struct {
	Env []string
	Dir string
}

// RunCommandInDir runs a command in dir and returns any failure.
func RunCommandInDir(dir string, name string, args ...string) error {
	return RunCommand(nil, dir, name, args...)
}

// RunCommand runs a command and adds execution context to errors.
func RunCommand(envVars []string, dir string, name string, args ...string) error {
	if err := ExecCommand(CommandOptions{Env: envVars, Dir: dir}, name, args...); err != nil {
		if dir == "" {
			return fmt.Errorf("command %q failed: %w", name, err)
		}
		return fmt.Errorf("command %q in %q failed: %w", name, dir, err)
	}
	return nil
}

// ExecCommand runs a command and returns any execution error to the caller.
func ExecCommand(options CommandOptions, name string, args ...string) error {
	execCmd := exec.Command(name, args...)
	applyCommandOptions(execCmd, options)
	execCmd.Stdout = os.Stdout
	execCmd.Stderr = os.Stderr
	return execCmd.Run()
}

// OutputCommand runs a command and returns its stdout without exiting the process.
func OutputCommand(options CommandOptions, name string, args ...string) ([]byte, error) {
	execCmd := exec.Command(name, args...)
	applyCommandOptions(execCmd, options)
	return execCmd.Output()
}

func applyCommandOptions(execCmd *exec.Cmd, options CommandOptions) {
	if len(options.Env) > 0 {
		execCmd.Env = append(os.Environ(), options.Env...)
	}
	if options.Dir != "" {
		execCmd.Dir = options.Dir
	}
}
