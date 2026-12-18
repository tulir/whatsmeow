// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package appstate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/util/cbcutil"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func expectBlobErr(t *testing.T, n int, err error) {
	t.Helper()
	if !errors.Is(err, ErrInvalidValueBlobLength) {
		t.Errorf("length %d: expected ErrInvalidValueBlobLength, got %v", n, err)
	}
}

var testKeyID = []byte("test-key-id")

// emptyAppStateStore is an AppStateStore that has no stored mutation MACs.
type emptyAppStateStore struct{ store.AppStateStore }

func (emptyAppStateStore) GetAppStateMutationMAC(context.Context, string, []byte) ([]byte, error) {
	return nil, nil
}

func newTestProcessor(t *testing.T) (*Processor, ExpandedAppStateKeys) {
	t.Helper()
	keys := expandAppStateKeys(bytes.Repeat([]byte{0x42}, 32))
	proc := NewProcessor(&store.Device{AppState: emptyAppStateStore{}}, waLog.Noop)
	proc.keyCache["dGVzdC1rZXktaWQ"] = keys
	return proc, keys
}

func newTestMutation(t *testing.T, index []string, blob []byte) *waServerSync.SyncdMutation {
	t.Helper()
	indexBytes, err := json.Marshal(index)
	mustNoError(t, err)
	indexMAC := sha256.Sum256(indexBytes)
	return &waServerSync.SyncdMutation{
		Operation: waServerSync.SyncdMutation_SET.Enum(),
		Record: &waServerSync.SyncdRecord{
			Index: &waServerSync.SyncdIndex{Blob: indexMAC[:]},
			Value: &waServerSync.SyncdValue{Blob: blob},
			KeyID: &waServerSync.KeyId{ID: testKeyID},
		},
	}
}

func newValidMutation(t *testing.T, keys ExpandedAppStateKeys, index []string) *waServerSync.SyncdMutation {
	t.Helper()
	indexBytes, err := json.Marshal(index)
	mustNoError(t, err)
	content, err := proto.Marshal(&waSyncAction.SyncActionData{Index: indexBytes, Padding: []byte{}, Version: proto.Int32(1)})
	mustNoError(t, err)
	encrypted, err := cbcutil.Encrypt(keys.ValueEncryption, nil, content)
	mustNoError(t, err)
	mac := generateContentMAC(waServerSync.SyncdMutation_SET, encrypted, testKeyID, keys.ValueMAC)
	mut := newTestMutation(t, index, append(encrypted, mac...))
	mut.Record.Index.Blob = concatAndHMAC(sha256.New, keys.Index, indexBytes)
	return mut
}

var shortBlobLengths = []int{0, 1, 31}

func TestDecodeMutation_ShortValueBlob(t *testing.T) {
	proc, _ := newTestProcessor(t)
	// Anything below 48 bytes can't fit both the IV and the MAC.
	for _, n := range []int{0, 1, 31, 32, 47} {
		mut := newTestMutation(t, []string{"a"}, make([]byte, n))
		_, _, _, _, _, err := proc.decodeMutation(t.Context(), mut, 0, true)
		expectBlobErr(t, n, err)
	}
}

func TestDecodeMutation_Valid(t *testing.T) {
	proc, keys := newTestProcessor(t)
	want := []string{"pin_v1", "123@s.whatsapp.net"}
	mut := newValidMutation(t, keys, want)
	indexMAC, valueMAC, index, action, _, err := proc.decodeMutation(t.Context(), mut, 0, true)
	mustNoError(t, err)
	if !slices.Equal(index, want) {
		t.Errorf("unexpected index %v", index)
	}
	if !bytes.Equal(indexMAC, mut.Record.Index.Blob) || len(valueMAC) != 32 || action == nil {
		t.Errorf("unexpected decode output")
	}
}

func TestUpdateHash_ShortValueBlob(t *testing.T) {
	_, keys := newTestProcessor(t)
	noPrev := func([]byte, int) ([]byte, error) { return nil, nil }
	for _, n := range shortBlobLengths {
		var hs HashState
		mut := newTestMutation(t, []string{"a"}, make([]byte, n))
		_, err := hs.updateHash([]*waServerSync.SyncdMutation{mut}, noPrev)
		expectBlobErr(t, n, err)
		if hs != (HashState{}) {
			t.Errorf("length %d: hash state modified on error", n)
		}
	}

	var hs HashState
	_, err := hs.updateHash([]*waServerSync.SyncdMutation{newValidMutation(t, keys, []string{"a"})}, noPrev)
	mustNoError(t, err)
	if hs == (HashState{}) {
		t.Error("hash state wasn't updated for valid mutation")
	}
}

func TestGeneratePatchMAC_ShortValueBlob(t *testing.T) {
	_, keys := newTestProcessor(t)
	for _, n := range shortBlobLengths {
		patch := &waServerSync.SyncdPatch{Mutations: []*waServerSync.SyncdMutation{
			newValidMutation(t, keys, []string{"a"}),
			newTestMutation(t, []string{"b"}, make([]byte, n)),
		}}
		_, err := generatePatchMAC(patch, WAPatchRegular, keys.PatchMAC, 1)
		expectBlobErr(t, n, err)
	}

	patch := &waServerSync.SyncdPatch{Mutations: []*waServerSync.SyncdMutation{newValidMutation(t, keys, []string{"a"})}}
	mac, err := generatePatchMAC(patch, WAPatchRegular, keys.PatchMAC, 1)
	mustNoError(t, err)
	if len(mac) != 32 {
		t.Errorf("unexpected patch MAC length %d", len(mac))
	}
}

func TestDecodePatches_ShortValueBlob(t *testing.T) {
	proc, _ := newTestProcessor(t)
	for _, n := range shortBlobLengths {
		list := &PatchList{
			Name: WAPatchRegular,
			Patches: []*waServerSync.SyncdPatch{{
				Version:   &waServerSync.SyncdVersion{Version: proto.Uint64(1)},
				Mutations: []*waServerSync.SyncdMutation{newTestMutation(t, []string{"a"}, make([]byte, n))},
			}},
		}
		_, _, err := proc.DecodePatches(t.Context(), list, HashState{}, false)
		expectBlobErr(t, n, err)
	}
}

func TestValidatePatch_PreviousSetInPatch(t *testing.T) {
	proc, keys := newTestProcessor(t)
	// Two SETs for the same index: the second one looks up the first one's value MAC from the patch.
	patch := &waServerSync.SyncdPatch{
		Version: &waServerSync.SyncdVersion{Version: proto.Uint64(1)},
		Mutations: []*waServerSync.SyncdMutation{
			newValidMutation(t, keys, []string{"a"}),
			newValidMutation(t, keys, []string{"a"}),
		},
	}
	newState, _, err := proc.validatePatch(t.Context(), WAPatchRegular, patch, HashState{}, false)
	mustNoError(t, err)
	if newState.Version != 1 {
		t.Errorf("unexpected version %d", newState.Version)
	}
}

func TestValueBlob_Boundaries(t *testing.T) {
	proc, keys := newTestProcessor(t)
	noPrev := func([]byte, int) ([]byte, error) { return nil, nil }

	// 32 bytes is enough for a value MAC, so these helpers must accept it.
	blob32 := bytes.Repeat([]byte{7}, 32)
	mac, err := getValueMAC(blob32)
	mustNoError(t, err)
	if !bytes.Equal(mac, blob32) {
		t.Errorf("unexpected value MAC %x", mac)
	}

	var hs HashState
	_, err = hs.updateHash([]*waServerSync.SyncdMutation{newTestMutation(t, []string{"a"}, blob32)}, noPrev)
	mustNoError(t, err)

	patch := &waServerSync.SyncdPatch{Mutations: []*waServerSync.SyncdMutation{newTestMutation(t, []string{"a"}, blob32)}}
	_, err = generatePatchMAC(patch, WAPatchRegular, keys.PatchMAC, 1)
	mustNoError(t, err)

	// 48 bytes (IV + MAC, empty ciphertext) passes the length check in decodeMutation,
	// but must fail later (MAC verification or decryption).
	mut := newTestMutation(t, []string{"a"}, make([]byte, 48))
	_, _, _, _, _, err = proc.decodeMutation(t.Context(), mut, 0, true)
	if err == nil || errors.Is(err, ErrInvalidValueBlobLength) {
		t.Errorf("expected non-length error for 48-byte blob, got %v", err)
	}
	_, _, _, _, _, err = proc.decodeMutation(t.Context(), mut, 0, false)
	if err == nil || errors.Is(err, ErrInvalidValueBlobLength) {
		t.Errorf("expected non-length decrypt error for 48-byte blob without MAC validation, got %v", err)
	}
}
