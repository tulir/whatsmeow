// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package appstate

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/store"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type memoryAppStateKeyStore struct {
	*store.NoopStore
	keys    map[string]*store.AppStateSyncKey
	errKeys map[string]error
	lookups map[string]int
}

func newMemoryAppStateKeyStore() *memoryAppStateKeyStore {
	return &memoryAppStateKeyStore{
		NoopStore: &store.NoopStore{},
		keys:      make(map[string]*store.AppStateSyncKey),
		errKeys:   make(map[string]error),
		lookups:   make(map[string]int),
	}
}

func (m *memoryAppStateKeyStore) GetAppStateSyncKey(_ context.Context, id []byte) (*store.AppStateSyncKey, error) {
	k := string(id)
	m.lookups[k]++
	if err, ok := m.errKeys[k]; ok {
		return nil, err
	}
	return m.keys[k], nil
}

func newTestProcessor(keyStore store.AppStateSyncKeyStore) *Processor {
	return NewProcessor(&store.Device{
		AppStateKeys: keyStore,
	}, waLog.Noop)
}

func TestGetMissingKeyIDsPatchMutations(t *testing.T) {
	ks := newMemoryAppStateKeyStore()
	presentPatchKey := []byte{0x01, 0x02, 0x03}
	presentMutKey := []byte{0x04, 0x05, 0x06}
	missingMutKey1 := []byte{0x07, 0x08, 0x09}
	missingMutKey2 := []byte{0x0a, 0x0b, 0x0c}

	ks.keys[string(presentPatchKey)] = &store.AppStateSyncKey{Data: []byte("patch-key")}
	ks.keys[string(presentMutKey)] = &store.AppStateSyncKey{Data: []byte("mut-key")}

	proc := newTestProcessor(ks)
	pl := &PatchList{
		Name: WAPatchRegularLow,
		Patches: []*waServerSync.SyncdPatch{
			{
				KeyID: &waServerSync.KeyId{ID: presentPatchKey},
				Mutations: []*waServerSync.SyncdMutation{
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: presentMutKey}}},
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: missingMutKey1}}},
					// Duplicate missing key should be deduplicated and only looked up once.
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: missingMutKey1}}},
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: missingMutKey2}}},
				},
			},
		},
	}

	got := proc.GetMissingKeyIDs(context.Background(), pl)
	want := [][]byte{missingMutKey1, missingMutKey2}
	if len(got) != len(want) {
		t.Fatalf("GetMissingKeyIDs() returned %d keys (%x), want %d (%x)", len(got), got, len(want), want)
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Errorf("GetMissingKeyIDs()[%d] = %x, want %x", i, got[i], want[i])
		}
	}
	if ks.lookups[string(missingMutKey1)] != 1 {
		t.Errorf("expected 1 store lookup for duplicate key %x, got %d", missingMutKey1, ks.lookups[string(missingMutKey1)])
	}
}

func TestGetMissingKeyIDsSnapshotPatchEdgeCases(t *testing.T) {
	ks := newMemoryAppStateKeyStore()
	snapKey := []byte{0x11}
	snapRecordKey := []byte{0x12}
	patchKey := []byte{0x13}
	patchMutKey := []byte{0x14}
	errKey := []byte{0x15}

	ks.errKeys[string(errKey)] = errors.New("db unavailable")

	proc := newTestProcessor(ks)

	if got := proc.GetMissingKeyIDs(context.Background(), nil); got != nil {
		t.Fatalf("GetMissingKeyIDs(nil) = %x, want nil", got)
	}

	pl := &PatchList{
		Name: WAPatchCriticalUnblockLow,
		Snapshot: &waServerSync.SyncdSnapshot{
			KeyID: &waServerSync.KeyId{ID: snapKey},
			Records: []*waServerSync.SyncdRecord{
				{KeyID: &waServerSync.KeyId{ID: snapRecordKey}},
				{KeyID: &waServerSync.KeyId{ID: []byte{}}}, // empty non-nil slice
				{KeyID: nil},
			},
		},
		Patches: []*waServerSync.SyncdPatch{
			{
				KeyID: &waServerSync.KeyId{ID: patchKey},
				Mutations: []*waServerSync.SyncdMutation{
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: snapRecordKey}}},
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: patchMutKey}}},
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: errKey}}},
					{Record: &waServerSync.SyncdRecord{KeyID: &waServerSync.KeyId{ID: []byte{}}}},
					{Record: nil},
				},
			},
		},
	}

	got := proc.GetMissingKeyIDs(context.Background(), pl)
	want := [][]byte{snapKey, snapRecordKey, patchKey, patchMutKey}
	if len(got) != len(want) {
		t.Fatalf("GetMissingKeyIDs() returned %d keys (%x), want %d (%x)", len(got), got, len(want), want)
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Errorf("GetMissingKeyIDs()[%d] = %x, want %x", i, got[i], want[i])
		}
	}
	if ks.lookups[""] != 0 {
		t.Errorf("expected 0 store lookups for empty key ID, got %d", ks.lookups[""])
	}
}
