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

package spx

import "github.com/goplus/spx/v4/internal/engine"

func Forever(call func()) {
	if call == nil {
		return
	}
	for {
		call()
		engine.YieldLoop()
	}
}

func Repeat(times int, call func()) {
	if call == nil {
		return
	}
	for range times {
		call()
		engine.YieldLoop()
	}
}

// The __xgo_autoclosure_ prefix preserves XGo's command-style condition syntax.
func RepeatUntil(__xgo_autoclosure_condition func() bool, call func()) {
	if call == nil || __xgo_autoclosure_condition == nil {
		return
	}
	for !__xgo_autoclosure_condition() {
		call()
		engine.YieldLoop()
	}
}

func WaitUntil(__xgo_autoclosure_condition func() bool) {
	if __xgo_autoclosure_condition == nil {
		return
	}
	for !__xgo_autoclosure_condition() {
		engine.YieldLoop()
	}
}

// Warp runs call in warp mode and restores the previous mode afterward.
func Warp(call func()) {
	if call == nil {
		return
	}
	previous := SetRunWithoutScreenRefresh(true)
	defer SetRunWithoutScreenRefresh(previous)
	call()
}

// Procedure runs call at a Scratch custom-procedure boundary.
// A stop-this-script signal exits the procedure and resumes its caller.
func Procedure(call func()) {
	if call == nil {
		return
	}
	// With GODEBUG=panicnil=1 a nil recovery can still be a panic.
	returned := false
	defer func() {
		if !returned {
			if v := recover(); !engine.IsStopThisScriptError(v) {
				panic(v)
			}
		}
	}()
	call()
	returned = true
}
