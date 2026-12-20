// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package richresponse

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"

	"go.mau.fi/util/exslices"
)

type RichResponse struct {
	ResponseID string               `json:"response_id"`
	Sections   []ViewModelContainer `json:"sections"`
	// TODO the format of these has changed
	//FooterSections  []ViewModelContainer `json:"footer_sections,omitempty"`
	//EmbeddedScreens []json.RawMessage    `json:"embedded_screens,omitempty"`
}

type ViewModelContainer struct {
	Model ViewModel `json:"view_model"`
}

type viewModelWrapper struct {
	Model json.RawMessage `json:"view_model"`
}

func (vmc *ViewModelContainer) UnmarshalJSON(data []byte) error {
	var wrapper viewModelWrapper
	err := json.Unmarshal(data, &wrapper)
	if err != nil {
		return err
	}
	vmc.Model = nil
	if len(wrapper.Model) == 0 || bytes.Equal(bytes.TrimSpace(wrapper.Model), []byte("null")) {
		return nil
	}
	val, err := unmarshalWithTypeName[UnknownViewModel](wrapper.Model, viewModelTypes)
	if err != nil {
		return err
	}
	vmc.Model = val.(ViewModel)
	return nil
}

type ViewModel interface {
	isViewModel()
	GetPrimitives() []Primitive
	String() string
}

var viewModelTypes = map[string]reflect.Type{
	"GenAISingleLayoutViewModel":  reflect.TypeFor[GenAISingleLayoutViewModel](),
	"GenAIGridLayoutViewModel":    reflect.TypeFor[GenAIGridLayoutViewModel](),
	"GenAIHScrollLayoutViewModel": reflect.TypeFor[GenAIHScrollLayoutViewModel](),
	"GenAIVStackLayoutViewModel":  reflect.TypeFor[GenAIVStackLayoutViewModel](),
}

var (
	_ ViewModel = (*GenAISingleLayoutViewModel)(nil)
	_ ViewModel = (*MultiLayoutViewModel)(nil)
	_ ViewModel = (UnknownViewModel)(nil)
)

func (*GenAISingleLayoutViewModel) isViewModel() {}
func (*MultiLayoutViewModel) isViewModel()       {}
func (UnknownViewModel) isViewModel()            {}

type GenAISingleLayoutViewModel struct {
	TypeName  string             `json:"__typename"`
	Primitive PrimitiveContainer `json:"primitive"`
}

func (vm *GenAISingleLayoutViewModel) String() string {
	if vm == nil || vm.Primitive.Value == nil {
		return ""
	}
	return vm.Primitive.Value.String()
}

func (vm *GenAISingleLayoutViewModel) GetPrimitives() []Primitive {
	return []Primitive{vm.Primitive.Value}
}

type MultiLayoutViewModel struct {
	TypeName   string               `json:"__typename"`
	Primitives []PrimitiveContainer `json:"primitives"`
}

func (vm *MultiLayoutViewModel) String() string {
	if vm == nil {
		return ""
	}
	return strings.Join(exslices.CastFunc(vm.Primitives, func(from PrimitiveContainer) string {
		if from.Value == nil {
			return ""
		}
		return from.Value.String()
	}), "\n")
}

func (vm *MultiLayoutViewModel) GetPrimitives() []Primitive {
	return exslices.CastFunc(vm.Primitives, func(from PrimitiveContainer) Primitive {
		return from.Value
	})
}

type GenAIGridLayoutViewModel = MultiLayoutViewModel
type GenAIHScrollLayoutViewModel = MultiLayoutViewModel
type GenAIVStackLayoutViewModel = MultiLayoutViewModel

type UnknownViewModel json.RawMessage

func (vm UnknownViewModel) GetPrimitives() []Primitive {
	return nil
}

func (vm UnknownViewModel) String() string {
	return ""
}
