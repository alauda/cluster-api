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
	"encoding/json"
	"testing"

	. "github.com/onsi/gomega"
)

type emptyCollectionsInner struct {
	Args   []string          `json:"args,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}

type emptyCollectionsTestObject struct {
	Inner        emptyCollectionsInner   `json:"inner,omitempty,omitzero"`
	InnerPtr     *emptyCollectionsInner  `json:"innerPtr,omitempty"`
	Items        []emptyCollectionsInner `json:"items,omitempty"`
	Taints       *[]string               `json:"taints,omitempty"`
	Required     []string                `json:"required"`
	Raw          []byte                  `json:"raw,omitempty"`
	NotSerialize []string                `json:"-"`
	unexported   []string
}

func TestDropEmptyOptionalCollections(t *testing.T) {
	g := NewWithT(t)

	obj := &emptyCollectionsTestObject{
		Inner:        emptyCollectionsInner{Args: []string{}, Labels: map[string]string{}},
		InnerPtr:     &emptyCollectionsInner{Args: []string{}},
		Items:        []emptyCollectionsInner{{Args: []string{}, Labels: map[string]string{"a": "b"}}},
		Taints:       &[]string{},
		Required:     []string{},
		Raw:          []byte{},
		NotSerialize: []string{},
		unexported:   []string{},
	}
	before, err := json.Marshal(obj)
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(string(before)).To(ContainSubstring(`"inner":{}`))

	DropEmptyOptionalCollections(obj)

	// Empty optional collections are nil now, so the omitzero parent is dropped.
	g.Expect(obj.Inner).To(Equal(emptyCollectionsInner{}))
	g.Expect(obj.InnerPtr).To(Equal(&emptyCollectionsInner{}))
	g.Expect(obj.Items[0].Args).To(BeNil())
	g.Expect(obj.Items[0].Labels).To(Equal(map[string]string{"a": "b"}))
	// Pointers to slices, fields without omitempty and byte slices are kept.
	g.Expect(obj.Taints).To(Equal(&[]string{}))
	g.Expect(obj.Required).To(Equal([]string{}))
	g.Expect(obj.Raw).To(Equal([]byte{}))
	// "-" has no omitempty either; unexported fields are never touched.
	g.Expect(obj.NotSerialize).To(Equal([]string{}))
	g.Expect(obj.unexported).To(Equal([]string{}))

	after, err := json.Marshal(obj)
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(string(after)).To(Equal(`{"innerPtr":{},"items":[{"labels":{"a":"b"}}],"taints":[],"required":[]}`))

	// Nil and non-pointer inputs are ignored.
	DropEmptyOptionalCollections(nil)
	DropEmptyOptionalCollections((*emptyCollectionsTestObject)(nil))
	DropEmptyOptionalCollections(emptyCollectionsTestObject{})
}
