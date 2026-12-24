// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package appstate

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestPatchOutputDeduplicatesAddedMACs(t *testing.T) {
	var out patchOutput
	idxA := bytes.Repeat([]byte{0x01}, 32)
	idxB := bytes.Repeat([]byte{0x02}, 32)
	idxC := bytes.Repeat([]byte{0x03}, 32)
	val1 := bytes.Repeat([]byte{0x11}, 32)
	val2 := bytes.Repeat([]byte{0x22}, 32)
	val3 := bytes.Repeat([]byte{0x33}, 32)
	val4 := bytes.Repeat([]byte{0x44}, 32)

	// Repeated SET for the same index overwrites value MAC in place.
	out.AddMAC(idxA, val1)
	out.AddMAC(idxB, val2)
	out.AddMAC(idxA, val3)

	if len(out.AddedMACs) != 2 {
		t.Fatalf("expected 2 added MACs, got %d", len(out.AddedMACs))
	}
	if !bytes.Equal(out.AddedMACs[0].IndexMAC, idxA) || !bytes.Equal(out.AddedMACs[0].ValueMAC, val3) {
		t.Fatalf("expected idxA to have latest value MAC val3, got %x", out.AddedMACs[0].ValueMAC)
	}

	// Removing an earlier element keeps the index map consistent for subsequent updates/removals.
	out.AddMAC(idxC, val4)
	out.RemoveMAC(idxA)
	if len(out.AddedMACs) != 2 {
		t.Fatalf("expected 2 added MACs after removing idxA, got %d", len(out.AddedMACs))
	}
	out.AddMAC(idxC, val1)
	if len(out.AddedMACs) != 2 {
		t.Fatalf("expected 2 added MACs after updating idxC, got %d", len(out.AddedMACs))
	}
	var foundC bool
	for _, mac := range out.AddedMACs {
		if bytes.Equal(mac.IndexMAC, idxC) {
			foundC = true
			if !bytes.Equal(mac.ValueMAC, val1) {
				t.Fatalf("expected idxC value MAC to be updated to val1, got %x", mac.ValueMAC)
			}
		}
	}
	if !foundC {
		t.Fatal("expected idxC to remain in AddedMACs")
	}

	// SET -> REMOVE -> SET for the same index records both the removal and the final value MAC.
	out.AddMAC(idxA, val2)
	if len(out.AddedMACs) != 3 {
		t.Fatalf("expected 3 added MACs after re-adding idxA, got %d", len(out.AddedMACs))
	}
	if len(out.RemovedMACs) != 1 || !bytes.Equal(out.RemovedMACs[0], idxA) {
		t.Fatalf("expected idxA in RemovedMACs, got %d entries", len(out.RemovedMACs))
	}
}

type uniqueMACAppStateStore struct {
	*store.NoopStore
	syncKey    *store.AppStateSyncKey
	storedMACs map[string][]byte
}

func (s *uniqueMACAppStateStore) GetAppStateSyncKey(_ context.Context, _ []byte) (*store.AppStateSyncKey, error) {
	return s.syncKey, nil
}

func (s *uniqueMACAppStateStore) PutAppStateVersion(_ context.Context, _ string, _ uint64, _ [128]byte) error {
	return nil
}

func (s *uniqueMACAppStateStore) DeleteAppStateMutationMACs(_ context.Context, name string, indexMACs [][]byte) error {
	for _, idx := range indexMACs {
		delete(s.storedMACs, fmt.Sprintf("%s:%x", name, idx))
	}
	return nil
}

func (s *uniqueMACAppStateStore) PutAppStateMutationMACs(_ context.Context, name string, version uint64, mutations []store.AppStateMutationMAC) error {
	seen := make(map[string]struct{}, len(mutations))
	for _, m := range mutations {
		pk := fmt.Sprintf("%s:%d:%x", name, version, m.IndexMAC)
		if _, dup := seen[pk]; dup {
			return fmt.Errorf("duplicate key value violates unique constraint (%s)", pk)
		}
		seen[pk] = struct{}{}
		s.storedMACs[fmt.Sprintf("%s:%x", name, m.IndexMAC)] = m.ValueMAC
	}
	return nil
}

func (s *uniqueMACAppStateStore) GetAppStateMutationMAC(_ context.Context, name string, indexMAC []byte) ([]byte, error) {
	return s.storedMACs[fmt.Sprintf("%s:%x", name, indexMAC)], nil
}

func TestDecodePatchesSameIndexSetTwiceInOnePatch(t *testing.T) {
	ctx := context.Background()
	keyID := []byte{1, 2, 3, 4}
	keyData := bytes.Repeat([]byte{0x42}, 32)
	memStore := &uniqueMACAppStateStore{
		NoopStore:  &store.NoopStore{},
		syncKey:    &store.AppStateSyncKey{Data: keyData},
		storedMACs: make(map[string][]byte),
	}
	proc := NewProcessor(&store.Device{AppState: memStore, AppStateKeys: memStore}, waLog.Noop)

	target := types.NewJID("12345", types.DefaultUserServer)
	patch1 := BuildPin(target, true)
	patch2 := BuildPin(target, false)
	patchInfo := PatchInfo{
		Timestamp: time.Unix(1700000001, 0),
		Type:      WAPatchRegularLow,
		Mutations: append(patch1.Mutations, patch2.Mutations...),
	}
	encodedBytes, err := proc.EncodePatch(ctx, keyID, HashState{}, patchInfo)
	if err != nil {
		t.Fatalf("EncodePatch failed: %v", err)
	}
	var encodedPatch waServerSync.SyncdPatch
	if err = proto.Unmarshal(encodedBytes, &encodedPatch); err != nil {
		t.Fatalf("Unmarshal SyncdPatch failed: %v", err)
	}
	encodedPatch.Version = &waServerSync.SyncdVersion{Version: proto.Uint64(1)}
	keys, err := proc.getAppStateKey(ctx, keyID)
	if err != nil {
		t.Fatalf("getAppStateKey failed: %v", err)
	}
	var state HashState
	state.Version = 1
	_, err = state.updateHash(encodedPatch.Mutations, func(indexMAC []byte, maxIndex int) ([]byte, error) {
		for i := maxIndex - 1; i >= 0; i-- {
			if bytes.Equal(encodedPatch.Mutations[i].GetRecord().GetIndex().GetBlob(), indexMAC) &&
				encodedPatch.Mutations[i].GetOperation() == waServerSync.SyncdMutation_SET {
				val := encodedPatch.Mutations[i].GetRecord().GetValue().GetBlob()
				return val[len(val)-32:], nil
			}
		}
		return nil, nil
	})
	if err != nil {
		t.Fatalf("updateHash failed: %v", err)
	}
	encodedPatch.SnapshotMAC = state.generateSnapshotMAC(WAPatchRegularLow, keys.SnapshotMAC)
	encodedPatch.PatchMAC = generatePatchMAC(&encodedPatch, WAPatchRegularLow, keys.PatchMAC, 1)

	mutations, newState, err := proc.DecodePatches(ctx, &PatchList{
		Name:    WAPatchRegularLow,
		Patches: []*waServerSync.SyncdPatch{&encodedPatch},
	}, HashState{}, true)
	if err != nil {
		t.Fatalf("DecodePatches failed: %v", err)
	}
	if newState.Version != 1 {
		t.Fatalf("expected version 1, got %d", newState.Version)
	}
	if len(mutations) != 2 {
		t.Fatalf("expected 2 decoded mutations, got %d", len(mutations))
	}
	if !bytes.Equal(mutations[0].IndexMAC, mutations[1].IndexMAC) {
		t.Fatalf("expected both mutations to share the same IndexMAC")
	}
	if mutations[0].Action.GetPinAction().GetPinned() != true ||
		mutations[1].Action.GetPinAction().GetPinned() != false {
		t.Fatalf("unexpected decoded pin actions: %v, %v",
			mutations[0].Action.GetPinAction().GetPinned(),
			mutations[1].Action.GetPinAction().GetPinned())
	}
	gotMAC := memStore.storedMACs[fmt.Sprintf("%s:%x", WAPatchRegularLow, mutations[1].IndexMAC)]
	if !bytes.Equal(gotMAC, mutations[1].ValueMAC) {
		t.Fatalf("expected stored MAC to equal second mutation's ValueMAC (%x), got %x", mutations[1].ValueMAC, gotMAC)
	}
}
