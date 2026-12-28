//go:build !spx_interpreter || !js || !wasm

package project

import "reflect"

// Native Go projects can define arbitrary getters on their own game types.
func lookupMethod(v reflect.Value, name string) member {
	m := v.MethodByName(name)
	if !m.IsValid() || !IsMonitorGetter(name, m.Type().NumIn(), m.Type().NumOut()) {
		return member{}
	}
	return member{read: func() any { return m.Call(nil)[0].Interface() }, method: m.Interface()}
}
