// Copyright (c) 2025 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package binary_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func unmarshalNode(t *testing.T, data string) binary.Node {
	t.Helper()
	var node binary.Node
	if err := json.Unmarshal([]byte(data), &node); err != nil {
		t.Fatalf("Failed to unmarshal %s: %v", data, err)
	}
	return node
}

func TestNode_UnmarshalJSON_MalformedJIDStaysString(t *testing.T) {
	for _, val := range []string{
		"1.bad@g.us",
		"1:bad@newsletter",
		"1:bad@broadcast",
		"1.bad@s.whatsapp.net",
		"1.2.3@s.whatsapp.net",
		"1:x@s.whatsapp.net",
	} {
		t.Run(val, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"Tag": "iq", "Attrs": map[string]any{"to": val}})
			if err != nil {
				t.Fatal(err)
			}
			node := unmarshalNode(t, string(data))
			got, ok := node.Attrs["to"].(string)
			if !ok {
				t.Fatalf("Expected attribute to stay a string, got %T (%v)", node.Attrs["to"], node.Attrs["to"])
			}
			if got != val {
				t.Errorf("Expected %q, got %q", val, got)
			}
		})
	}
}

func TestNode_UnmarshalJSON_Attrs(t *testing.T) {
	node := unmarshalNode(t, `{"Tag":"iq","Attrs":{
		"user":"123@s.whatsapp.net",
		"device":"123:4@s.whatsapp.net",
		"group":"123-456@g.us",
		"newsletter":"123@newsletter",
		"broadcast":"123@broadcast",
		"other":"hello",
		"otherserver":"123@example.com",
		"num":42,
		"bool":true
	}}`)
	expected := binary.Attrs{
		"user":        types.JID{User: "123", Server: types.DefaultUserServer},
		"device":      types.JID{User: "123", Device: 4, Server: types.DefaultUserServer},
		"group":       types.JID{User: "123-456", Server: types.GroupServer},
		"newsletter":  types.JID{User: "123", Server: types.NewsletterServer},
		"broadcast":   types.JID{User: "123", Server: types.BroadcastServer},
		"other":       "hello",
		"otherserver": "123@example.com",
		"num":         int64(42),
		"bool":        true,
	}
	if !reflect.DeepEqual(node.Attrs, expected) {
		t.Errorf("Unexpected attrs:\n got: %#v\nwant: %#v", node.Attrs, expected)
	}
}

func TestNode_JSONRoundTrip(t *testing.T) {
	for name, node := range map[string]binary.Node{
		"NilContent": {Tag: "iq", Attrs: binary.Attrs{"id": "abc"}},
		"NodeContent": {Tag: "iq", Attrs: binary.Attrs{"to": types.JID{User: "123", Server: types.DefaultUserServer}}, Content: []binary.Node{
			{Tag: "child", Attrs: binary.Attrs{"n": int64(5)}, Content: []byte("hi")},
			{Tag: "empty", Attrs: binary.Attrs{}},
		}},
		"BytesContent": {Tag: "iq", Attrs: binary.Attrs{}, Content: []byte{0, 1, 2, 255}},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(node)
			if err != nil {
				t.Fatal(err)
			}
			var got binary.Node
			if err = json.Unmarshal(data, &got); err != nil {
				t.Fatalf("Failed to unmarshal %s: %v", data, err)
			}
			if !reflect.DeepEqual(got, node) {
				t.Errorf("Round trip mismatch:\n got: %#v\nwant: %#v", got, node)
			}
		})
	}
}

func TestNode_UnmarshalJSON_NullContent(t *testing.T) {
	for name, data := range map[string]string{
		"Null":    `{"Tag":"iq","Content":null}`,
		"Omitted": `{"Tag":"iq"}`,
	} {
		t.Run(name, func(t *testing.T) {
			node := unmarshalNode(t, data)
			if node.Tag != "iq" || node.Content != nil {
				t.Errorf("Unexpected node %#v", node)
			}
		})
	}
}

func TestNode_UnmarshalJSON_ReuseClearsContent(t *testing.T) {
	t.Run("NullClears", func(t *testing.T) {
		node := binary.Node{Tag: "old", Content: []binary.Node{{Tag: "child"}}}
		if err := json.Unmarshal([]byte(`{"Tag":"iq","Content":null}`), &node); err != nil {
			t.Fatal(err)
		}
		if node.Tag != "iq" || node.Content != nil {
			t.Errorf("Expected content to be cleared, got %#v", node)
		}
	})
	t.Run("OmittedPreserves", func(t *testing.T) {
		node := binary.Node{Tag: "old", Content: []binary.Node{{Tag: "child"}}}
		if err := json.Unmarshal([]byte(`{"Tag":"iq"}`), &node); err != nil {
			t.Fatal(err)
		}
		children, ok := node.Content.([]binary.Node)
		if node.Tag != "iq" || !ok || len(children) != 1 || children[0].Tag != "child" {
			t.Errorf("Expected content to be preserved, got %#v", node)
		}
	})
}

func TestNode_UnmarshalJSON_InvalidContent(t *testing.T) {
	for name, data := range map[string]string{
		"Number":      `{"Tag":"iq","Content":1}`,
		"Bool":        `{"Tag":"iq","Content":true}`,
		"Object":      `{"Tag":"iq","Content":{}}`,
		"BadBase64":   `{"Tag":"iq","Content":"!!!"}`,
		"BadChildren": `{"Tag":"iq","Content":[1]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var node binary.Node
			if err := json.Unmarshal([]byte(data), &node); err == nil {
				t.Errorf("Expected error, got node %#v", node)
			}
		})
	}
}
