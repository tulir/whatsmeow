// Copyright (c) 2025 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"encoding/binary"
	"testing"
)

var testReportingConfig = []reportingField{
	{FieldNumber: 1},
	{FieldNumber: 2},
	{FieldNumber: 3},
	{FieldNumber: 4},
	{FieldNumber: 5, IsMessage: true, Subfields: []reportingField{{FieldNumber: 1}}},
}

func manyRepeated() (in, want []byte) {
	var f1, f2, f3 []byte
	for i := byte(0); i < 30; i++ {
		f2 = append(f2, 0x10, i)
		switch i % 3 {
		case 0:
			in = append(in, 0x18, i)
			f3 = append(f3, 0x18, i)
		case 1:
			in = append(in, 0x08, i)
			f1 = append(f1, 0x08, i)
		}
		in = append(in, 0x10, i)
	}
	want = append(append(f1, f2...), f3...)
	return
}

var manyRepeatedIn, manyRepeatedWant = manyRepeated()

func TestExtractReportingTokenContent_Valid(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want []byte
	}{
		{"empty", nil, nil},
		{"all wire types sorted", []byte{
			0x25, 1, 2, 3, 4, // field 4 fixed32
			0x08, 0x96, 0x01, // field 1 varint
			0x19, 1, 2, 3, 4, 5, 6, 7, 8, // field 3 fixed64
			0x12, 0x02, 'h', 'i', // field 2 bytes
		}, []byte{
			0x08, 0x96, 0x01,
			0x12, 0x02, 'h', 'i',
			0x19, 1, 2, 3, 4, 5, 6, 7, 8,
			0x25, 1, 2, 3, 4,
		}},
		{"unknown fields skipped", []byte{
			0x40, 0x01, // field 8 varint
			0x08, 0x01, // field 1
			0x49, 1, 2, 3, 4, 5, 6, 7, 8, // field 9 fixed64
			0x52, 0x01, 'x', // field 10 bytes
			0x5d, 1, 2, 3, 4, // field 11 fixed32
		}, []byte{0x08, 0x01}},
		{"nested subfields", []byte{
			0x2a, 0x07, // field 5, len 7
			0x08, 0x07, // subfield 1
			0x10, 0x09, // subfield 2, not configured
			0x1a, 0x01, 'z', // subfield 3, not configured
		}, []byte{0x2a, 0x02, 0x08, 0x07}},
		{"nested with no kept subfields dropped", []byte{
			0x2a, 0x02, 0x10, 0x09,
			0x08, 0x01,
		}, []byte{0x08, 0x01}},
		{"repeated fields keep wire order", []byte{
			0x12, 0x01, 'c',
			0x08, 0x01,
			0x12, 0x01, 'a',
			0x08, 0x02,
			0x12, 0x01, 'b',
		}, []byte{
			0x08, 0x01,
			0x08, 0x02,
			0x12, 0x01, 'c',
			0x12, 0x01, 'a',
			0x12, 0x01, 'b',
		}},
		{"many repeated fields keep wire order", manyRepeatedIn, manyRepeatedWant},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := extractReportingTokenContent(tc.in, testReportingConfig)
			if !ok {
				t.Fatal("expected ok")
			}
			if !bytes.Equal(got, tc.want) {
				t.Errorf("got %x, want %x", got, tc.want)
			}
		})
	}
}

func TestExtractReportingTokenContent_Malformed(t *testing.T) {
	overflowVarint := bytes.Repeat([]byte{0xff}, 10)
	overflowVarint = append(overflowVarint, 0x02)
	hugeLen := append(bytes.Repeat([]byte{0xff}, 9), 0x01)                         // MaxUint64
	intOverflowLen := []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x40} // 1<<62... fits int, far exceeds data

	cat := func(parts ...[]byte) []byte {
		var out []byte
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	tests := map[string][]byte{
		"truncated tag":                   {0x80},
		"overflowing tag":                 overflowVarint,
		"invalid wire type 3":             {0x0b},
		"invalid wire type 4":             {0x0c},
		"invalid wire type 6":             {0x0e},
		"invalid wire type 7":             {0x0f},
		"invalid wire type unknown field": {0x43},
		"invalid wire type 7 unknown":     {0x47},
		"field number zero":               {0x00, 0x01},
		"field number zero bytes":         {0x02, 0x01, 'a'},
		"field number too large":          cat(binary.AppendUvarint(nil, uint64(1<<29)<<3), []byte{0x01}),
		"field number truncates to 1":     cat(binary.AppendUvarint(nil, (uint64(1)<<32|1)<<3), []byte{0x01}),
		"valid then field number zero":    {0x08, 0x01, 0x00, 0x01},
		"valid then malformed nested":     {0x08, 0x01, 0x2a, 0x03, 0x08, 0x01, 0x80},
		"nested malformed wire type":      {0x08, 0x01, 0x2a, 0x01, 0x0f},
		"extract varint missing":          {0x08},
		"extract varint truncated":        {0x08, 0x80},
		"extract varint overflow":         cat([]byte{0x08}, overflowVarint),
		"skip varint missing":             {0x40},
		"skip varint truncated":           {0x40, 0x80},
		"skip varint overflow":            cat([]byte{0x40}, overflowVarint),
		"extract 64bit truncated":         {0x09, 1, 2, 3, 4, 5, 6, 7},
		"skip 64bit truncated":            {0x41, 1, 2, 3, 4, 5, 6, 7},
		"extract 32bit truncated":         {0x0d, 1, 2, 3},
		"skip 32bit truncated":            {0x45, 1, 2, 3},
		"extract bytes missing length":    {0x0a},
		"extract bytes truncated length":  {0x0a, 0x80},
		"extract bytes too long":          {0x0a, 0x05, 'a', 'b'},
		"extract bytes max uint64 length": cat([]byte{0x0a}, hugeLen, []byte{'a'}),
		"extract bytes huge length":       cat([]byte{0x0a}, intOverflowLen, []byte{'a'}),
		"skip bytes missing length":       {0x42},
		"skip bytes truncated length":     {0x42, 0x80},
		"skip bytes too long":             {0x42, 0x05, 'a', 'b'},
		"skip bytes max uint64 length":    cat([]byte{0x42}, hugeLen, []byte{'a'}),
		"skip bytes huge length":          cat([]byte{0x42}, intOverflowLen, []byte{'a'}),
		"valid field then truncated":      {0x08, 0x01, 0x0d, 1},
		"valid field then truncated skip": {0x08, 0x01, 0x45, 1},
		"truncated after unknown field":   {0x40, 0x01, 0x80},
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if got, ok := extractReportingTokenContent(in, testReportingConfig); ok || got != nil {
				t.Errorf("expected nil, false, got %x, %v", got, ok)
			}
		})
	}
}
