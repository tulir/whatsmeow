package binary

import (
	"errors"
	"math"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestMarshalUnsupportedTypesReturnError(t *testing.T) {
	cases := []struct {
		name string
		node Node
	}{
		{
			name: "unsupported attribute type",
			node: Node{
				Tag:   "iq",
				Attrs: Attrs{"bad": 3.14},
			},
		},
		{
			name: "unsupported content type",
			node: Node{
				Tag:     "iq",
				Content: struct{}{},
			},
		},
		{
			name: "unsupported nested child content type",
			node: Node{
				Tag: "iq",
				Content: []Node{{
					Tag:     "child",
					Content: []string{"nope"},
				}},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := Marshal(tc.node)
			if !errors.Is(err, ErrInvalidType) {
				t.Fatalf("expected ErrInvalidType, got data=%v err=%v", data, err)
			}
		})
	}
}

func TestMarshalRejectsListSizeOverflow(t *testing.T) {
	children := make([]Node, math.MaxUint16+1)
	for i := range children {
		children[i] = Node{Tag: "item"}
	}
	if _, err := Marshal(Node{Tag: "list", Content: children}); err == nil {
		t.Fatal("expected error for list exceeding uint16 max size")
	}
}

func TestMarshalRejectsADJIDDeviceOverflow(t *testing.T) {
	jid := types.JID{
		User:   "1234567890",
		Server: types.DefaultUserServer,
		Device: math.MaxUint8 + 1,
	}
	if _, err := Marshal(Node{
		Tag:   "message",
		Attrs: Attrs{"to": jid},
	}); err == nil {
		t.Fatal("expected error for AD JID device exceeding uint8 max")
	}
}

func TestMarshalRoundTrip(t *testing.T) {
	jid := types.JID{
		User:   "1234567890",
		Server: types.DefaultUserServer,
		Device: 2,
	}
	orig := Node{
		Tag: "message",
		Attrs: Attrs{
			"id":   "ABC123",
			"to":   jid,
			"type": "text",
		},
		Content: []Node{
			{Tag: "body", Content: []byte("hello")},
		},
	}

	raw, err := Marshal(orig)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	unpacked, err := Unpack(raw)
	if err != nil {
		t.Fatalf("Unpack failed: %v", err)
	}
	got, err := Unmarshal(unpacked)
	if err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if got.Tag != orig.Tag {
		t.Fatalf("tag mismatch: got %q want %q", got.Tag, orig.Tag)
	}
	if gotJID, ok := got.Attrs["to"].(types.JID); !ok || gotJID != jid {
		t.Fatalf("jid mismatch: got %#v want %#v", got.Attrs["to"], jid)
	}
	children := got.GetChildren()
	if len(children) != 1 || children[0].Tag != "body" || string(children[0].Content.([]byte)) != "hello" {
		t.Fatalf("children mismatch: got %#v", children)
	}
}
