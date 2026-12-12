/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

package ispx

import "github.com/goplus/ixgo/xgodebug"

// ScriptDebugger observes script execution through [xgodebug.Install] and
// [xgodebug.LoadScript]. A debugger that pauses execution should implement
// Unbind() to release suspended callbacks on shutdown or rebuild.
type ScriptDebugger = xgodebug.Observer

// WithScriptDebugger generates SSA debug references for this interpreter.
func WithScriptDebugger(debugger ScriptDebugger) InitOption {
	return func(options *initOptions) { options.debugger = debugger }
}

type debuggerBinding struct {
	observer ScriptDebugger
	started  bool // Run can leave script callbacks installed after it returns.
}

func (b *debuggerBinding) release() {
	d, ok := b.observer.(interface{ Unbind() })
	*b = debuggerBinding{} // Clear first so a panic cannot trigger a second Unbind.
	if ok {
		d.Unbind()
	}
}
