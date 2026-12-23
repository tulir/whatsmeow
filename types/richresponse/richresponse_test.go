// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package richresponse

import (
	"encoding/json"
	"testing"
)

func TestViewModelContainerUnmarshalJSON(t *testing.T) {
	t.Run("valid known view model", func(t *testing.T) {
		var vmc ViewModelContainer
		input := `{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{"__typename":"GenAIMarkdownTextUXPrimitive","text":"hello {{tag}}world{{/tag}}"}}}`
		if err := json.Unmarshal([]byte(input), &vmc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		single, ok := vmc.Model.(*GenAISingleLayoutViewModel)
		if !ok {
			t.Fatalf("expected *GenAISingleLayoutViewModel, got %T", vmc.Model)
		}
		if got := single.String(); got != "hello world" {
			t.Fatalf("expected %q, got %q", "hello world", got)
		}
	})

	t.Run("unknown view model", func(t *testing.T) {
		var vmc ViewModelContainer
		input := `{"view_model":{"__typename":"FutureLayoutViewModel","foo":"bar"}}`
		if err := json.Unmarshal([]byte(input), &vmc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := vmc.Model.(UnknownViewModel); !ok {
			t.Fatalf("expected UnknownViewModel, got %T", vmc.Model)
		}
	})

	t.Run("missing or null view_model clears Model", func(t *testing.T) {
		for _, input := range []string{`{}`, `{"view_model":null}`} {
			vmc := ViewModelContainer{Model: UnknownViewModel(`{}`)}
			if err := json.Unmarshal([]byte(input), &vmc); err != nil {
				t.Fatalf("input %s: unexpected error: %v", input, err)
			}
			if vmc.Model != nil {
				t.Fatalf("input %s: expected nil Model, got %T", input, vmc.Model)
			}
		}
	})

	t.Run("invalid view_model returns error", func(t *testing.T) {
		cases := []string{
			`{"view_model":123}`,
			`{"view_model":{"__typename":"GenAIVStackLayoutViewModel","primitives":"not-a-list"}}`,
			`{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{"__typename":"GenAISpacerPrimitive","spacing":"bad"}}}`,
		}
		for _, input := range cases {
			var vmc ViewModelContainer
			if err := json.Unmarshal([]byte(input), &vmc); err == nil {
				t.Fatalf("input %s: expected error, got nil (Model=%#v)", input, vmc.Model)
			}
		}
	})
}

func TestPrimitiveContainerUnmarshalJSON(t *testing.T) {
	t.Run("valid known primitive", func(t *testing.T) {
		var pc PrimitiveContainer
		input := `{"__typename":"GenAISpacerPrimitive","spacing":12}`
		if err := json.Unmarshal([]byte(input), &pc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		spacer, ok := pc.Value.(*GenAISpacerPrimitive)
		if !ok {
			t.Fatalf("expected *GenAISpacerPrimitive, got %T", pc.Value)
		}
		if spacer.Spacing != 12 {
			t.Fatalf("expected spacing 12, got %d", spacer.Spacing)
		}
	})

	t.Run("unknown primitive", func(t *testing.T) {
		var pc PrimitiveContainer
		input := `{"__typename":"FuturePrimitive","x":1}`
		if err := json.Unmarshal([]byte(input), &pc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := pc.Value.(UnknownPrimitive); !ok {
			t.Fatalf("expected UnknownPrimitive, got %T", pc.Value)
		}
	})

	t.Run("null clears Value", func(t *testing.T) {
		pc := PrimitiveContainer{Value: &GenAISpacerPrimitive{Spacing: 8}}
		if err := json.Unmarshal([]byte(`null`), &pc); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pc.Value != nil {
			t.Fatalf("expected nil Value, got %T", pc.Value)
		}
	})

	t.Run("invalid primitive returns error", func(t *testing.T) {
		cases := []string{
			`123`,
			`[]`,
			`{"__typename":"GenAISpacerPrimitive","spacing":"bad"}`,
		}
		for _, input := range cases {
			var pc PrimitiveContainer
			if err := json.Unmarshal([]byte(input), &pc); err == nil {
				t.Fatalf("input %s: expected error, got nil (Value=%#v)", input, pc.Value)
			}
		}
	})
}

func TestStringNilSafety(t *testing.T) {
	var nilSingle *GenAISingleLayoutViewModel
	if got := nilSingle.String(); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
	emptySingle := &GenAISingleLayoutViewModel{}
	if got := emptySingle.String(); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}

	var nilMulti *MultiLayoutViewModel
	if got := nilMulti.String(); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
	multi := &MultiLayoutViewModel{
		Primitives: []PrimitiveContainer{
			{Value: &GenAIMetadataTextPrimitive{Text: "first"}},
			{},
			{Value: &GenAIMetadataTextPrimitive{Text: "third"}},
		},
	}
	if got := multi.String(); got != "first\n\nthird" {
		t.Fatalf("expected %q, got %q", "first\n\nthird", got)
	}

	var nilRow *TableRow
	if got := nilRow.String(); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
	tbl := &GenATableUXPrimitive{
		Rows: []*TableRow{
			{Cells: []string{"a", "b"}},
			nil,
		},
	}
	if got := tbl.String(); got != "a | b\n" {
		t.Fatalf("expected %q, got %q", "a | b\n", got)
	}
}
