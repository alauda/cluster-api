/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package conversion

import (
	"reflect"
	"strings"
)

// DropEmptyOptionalCollections walks obj, which must be a pointer to a struct, and sets every
// non-nil but empty slice or map field whose json tag has omitempty to nil.
//
// Older API versions accept empty maps and lists, e.g. kubeletExtraArgs: {} or certSANs: [].
// After conversion to the hub they are empty but non-nil. Such a field is omitted from JSON
// either way, but it keeps its parent struct non-zero, so a parent marked omitzero is
// serialized as {}. Many hub structs require at least one property, so the stored object is
// rejected as soon as it is created again in the hub version, e.g. when a MachineSet clones a
// KubeadmConfigTemplate into a KubeadmConfig.
//
// The serialized form of the changed fields does not change, so this is not a semantic change.
// Pointers to slices are left alone: an empty list behind a pointer is serialized and can be
// meaningful (e.g. taints: []). Byte slices are left alone as well.
func DropEmptyOptionalCollections(obj interface{}) {
	v := reflect.ValueOf(obj)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return
	}
	dropEmptyOptionalCollections(v.Elem())
}

func dropEmptyOptionalCollections(v reflect.Value) {
	switch v.Kind() {
	case reflect.Ptr:
		if !v.IsNil() && v.Elem().Kind() == reflect.Struct {
			dropEmptyOptionalCollections(v.Elem())
		}
	case reflect.Struct:
		t := v.Type()
		for i := range t.NumField() {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			f := v.Field(i)
			switch f.Kind() {
			case reflect.Slice:
				if f.Type().Elem().Kind() == reflect.Uint8 {
					continue
				}
				if !f.IsNil() && f.Len() == 0 && hasOmitEmpty(sf) && f.CanSet() {
					f.Set(reflect.Zero(f.Type()))
					continue
				}
				for j := range f.Len() {
					dropEmptyOptionalCollections(f.Index(j))
				}
			case reflect.Map:
				if !f.IsNil() && f.Len() == 0 && hasOmitEmpty(sf) && f.CanSet() {
					f.Set(reflect.Zero(f.Type()))
				}
			case reflect.Struct, reflect.Ptr:
				dropEmptyOptionalCollections(f)
			}
		}
	}
}

func hasOmitEmpty(sf reflect.StructField) bool {
	tag, ok := sf.Tag.Lookup("json")
	if !ok {
		return false
	}
	for _, opt := range strings.Split(tag, ",")[1:] {
		if opt == "omitempty" {
			return true
		}
	}
	return false
}
