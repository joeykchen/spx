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

// Command ai runs the SPX Web preview with Builder AI.
package main

import (
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai"
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/transport"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	"github.com/goplus/spx/v4/pkg/ispx/web"
)

func main() {
	transport.Init()
	if err := web.InitBuilder(compiler.New(ispxai.Extension()).Compile); err != nil {
		panic(err)
	}
	select {}
}
