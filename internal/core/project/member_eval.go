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

import (
	"fmt"
	"reflect"
)

//go:generate go run ../../cmd/propertygen

// IsMonitorGetter applies the same rule to native methods and the Web
// property table. WaitNextFrame returns a value but suspends the coroutine.
// The parameter count excludes the receiver.
func IsMonitorGetter(name string, params, results int) bool {
	return params == 0 && results == 1 && name != "WaitNextFrame"
}

// A bound method retains its original function for explicit method text.
// A lowercase property invokes read each time, as does a live field.
type member struct {
	read   func() any
	method any
}

func ResolveMemberValueEval(target reflect.Value, name string, from int) func() any {
	m, _ := resolveMember(target, name, from)
	return m.read
}

func ResolveMemberStringEval(target reflect.Value, name string, from int) func() string {
	eval := ResolveMemberTextEval(target, name, from)
	if eval == nil {
		return nil
	}
	return func() string {
		text, _ := eval()
		return text
	}
}

// ResolveMemberTextEval returns the rendered text and source value of a member.
// The source value lets callers preserve type-specific formatting decisions.
func ResolveMemberTextEval(target reflect.Value, name string, from int) func() (string, any) {
	m, alias := resolveMember(target, name, from)
	if m.read == nil {
		return nil
	}
	return func() (string, any) {
		if m.method != nil && !alias {
			return fmt.Sprintf("%p", m.method), nil
		}
		v := m.read()
		if alias {
			switch v.(type) {
			case float32, float64:
				return fmt.Sprintf("%.2f", v), v
			}
		}
		return fmt.Sprint(v), v
	}
}

func resolveMember(target reflect.Value, name string, from int) (member, bool) {
	if ref := getValueRef(target, name, from); ref.IsValid() {
		return member{read: ref.Interface}, false
	}
	// A pointer to an interface has no methods. Resolve getters on the
	// actual receiver, including interface-valued targets such as Camera.
	if target.Kind() == reflect.Interface {
		target = target.Elem()
		if target.Kind() == reflect.Pointer && target.IsNil() {
			return member{}, false
		}
	}
	if target.Kind() != reflect.Pointer && target.CanAddr() {
		target = target.Addr()
	}
	if !target.IsValid() || !target.CanInterface() {
		return member{}, false
	}
	// Only exported methods can be getters. XGo maps a leading lowercase
	// letter to its uppercase spelling after the exact field search.
	alias := name != "" && name[0] >= 'a' && name[0] <= 'z'
	if alias {
		name = string(rune(name[0])+('A'-'a')) + name[1:]
	}
	return lookupMethod(target, name), alias
}

func getValueRef(target reflect.Value, name string, from int) reflect.Value {
	if valPtr := findPromotedFieldPtr(target, name, from); valPtr != nil {
		return reflect.ValueOf(valPtr).Elem()
	}
	return reflect.Value{}
}
