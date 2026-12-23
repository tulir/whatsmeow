package appstate

import (
	"bytes"
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type memoryAppStateSyncKeyStore struct {
	keys map[string]*store.AppStateSyncKey
}

func (m *memoryAppStateSyncKeyStore) PutAppStateSyncKey(_ context.Context, id []byte, key store.AppStateSyncKey) error {
	cp := key
	m.keys[string(id)] = &cp
	return nil
}

func (m *memoryAppStateSyncKeyStore) GetAppStateSyncKey(_ context.Context, id []byte) (*store.AppStateSyncKey, error) {
	return m.keys[string(id)], nil
}

func (m *memoryAppStateSyncKeyStore) GetLatestAppStateSyncKeyID(_ context.Context) ([]byte, error) {
	return nil, nil
}

func (m *memoryAppStateSyncKeyStore) GetAllAppStateSyncKeys(_ context.Context) ([]*store.AppStateSyncKey, error) {
	return nil, nil
}

type memoryAppStateStore struct {
	macs map[string][]byte
}

func (m *memoryAppStateStore) PutAppStateVersion(_ context.Context, _ string, _ uint64, _ [128]byte) error {
	return nil
}

func (m *memoryAppStateStore) GetAppStateVersion(_ context.Context, _ string) (uint64, [128]byte, error) {
	return 0, [128]byte{}, nil
}

func (m *memoryAppStateStore) DeleteAppStateVersion(_ context.Context, _ string) error {
	return nil
}

func (m *memoryAppStateStore) PutAppStateMutationMACs(_ context.Context, name string, _ uint64, mutations []store.AppStateMutationMAC) error {
	for _, mut := range mutations {
		m.macs[name+":"+string(mut.IndexMAC)] = bytes.Clone(mut.ValueMAC)
	}
	return nil
}

func (m *memoryAppStateStore) DeleteAppStateMutationMACs(_ context.Context, name string, indexMACs [][]byte) error {
	for _, idx := range indexMACs {
		delete(m.macs, name+":"+string(idx))
	}
	return nil
}

func (m *memoryAppStateStore) GetAppStateMutationMAC(_ context.Context, name string, indexMAC []byte) ([]byte, error) {
	return bytes.Clone(m.macs[name+":"+string(indexMAC)]), nil
}

func TestEncodePatchDuplicateIndexMatchesValidatePatch(t *testing.T) {
	ctx := context.Background()
	keyID := []byte{1, 2, 3, 4}
	keyData := bytes.Repeat([]byte{0x42}, 32)

	keyStore := &memoryAppStateSyncKeyStore{
		keys: map[string]*store.AppStateSyncKey{
			string(keyID): {Data: keyData},
		},
	}
	appStore := &memoryAppStateStore{macs: make(map[string][]byte)}
	proc := NewProcessor(&store.Device{
		AppStateKeys: keyStore,
		AppState:     appStore,
	}, waLog.Noop)

	target := types.NewJID("1234567890", types.DefaultUserServer)
	ts := time.Unix(1700000000, 0)

	// Case 1: duplicate index within a single patch when the index is not yet in the store.
	patch1Info := PatchInfo{
		Timestamp: ts,
		Type:      WAPatchRegularLow,
		Mutations: []MutationInfo{
			newPinMutationInfo(target, true),
			newPinMutationInfo(target, false),
		},
	}
	encoded1, err := proc.EncodePatch(ctx, keyID, HashState{}, patch1Info)
	if err != nil {
		t.Fatalf("EncodePatch (case 1) failed: %v", err)
	}
	var patch1 waServerSync.SyncdPatch
	if err := proto.Unmarshal(encoded1, &patch1); err != nil {
		t.Fatalf("proto.Unmarshal (case 1) failed: %v", err)
	}
	patch1.Version = &waServerSync.SyncdVersion{Version: proto.Uint64(1)}

	state1, _, err := proc.validatePatch(ctx, WAPatchRegularLow, &patch1, HashState{}, true)
	if err != nil {
		t.Fatalf("validatePatch rejected EncodePatch output (case 1): %v", err)
	}
	keys, err := proc.getAppStateKey(ctx, keyID)
	if err != nil {
		t.Fatalf("getAppStateKey failed: %v", err)
	}
	if !bytes.Equal(state1.generateSnapshotMAC(WAPatchRegularLow, keys.SnapshotMAC), patch1.GetSnapshotMAC()) {
		t.Fatalf("snapshot MAC mismatch after case 1")
	}

	// Persist final MAC from patch 1 into the store.
	lastMut := patch1.Mutations[len(patch1.Mutations)-1]
	lastVal := lastMut.GetRecord().GetValue().GetBlob()
	err = appStore.PutAppStateMutationMACs(ctx, string(WAPatchRegularLow), 1, []store.AppStateMutationMAC{{
		IndexMAC: lastMut.GetRecord().GetIndex().GetBlob(),
		ValueMAC: lastVal[len(lastVal)-32:],
	}})
	if err != nil {
		t.Fatalf("PutAppStateMutationMACs failed: %v", err)
	}

	// Case 2: duplicate index within a single patch when the index already exists in the store.
	patch2Info := PatchInfo{
		Timestamp: ts.Add(time.Minute),
		Type:      WAPatchRegularLow,
		Mutations: []MutationInfo{
			newPinMutationInfo(target, true),
			{
				Index:   []string{IndexPin, target.String()},
				Version: 5,
				Value: &waSyncAction.SyncActionValue{
					PinAction: &waSyncAction.PinAction{Pinned: proto.Bool(false)},
				},
			},
		},
	}
	encoded2, err := proc.EncodePatch(ctx, keyID, state1, patch2Info)
	if err != nil {
		t.Fatalf("EncodePatch (case 2) failed: %v", err)
	}
	var patch2 waServerSync.SyncdPatch
	if err := proto.Unmarshal(encoded2, &patch2); err != nil {
		t.Fatalf("proto.Unmarshal (case 2) failed: %v", err)
	}
	patch2.Version = &waServerSync.SyncdVersion{Version: proto.Uint64(2)}

	state2, _, err := proc.validatePatch(ctx, WAPatchRegularLow, &patch2, state1, true)
	if err != nil {
		t.Fatalf("validatePatch rejected EncodePatch output (case 2): %v", err)
	}
	if !bytes.Equal(state2.generateSnapshotMAC(WAPatchRegularLow, keys.SnapshotMAC), patch2.GetSnapshotMAC()) {
		t.Fatalf("snapshot MAC mismatch after case 2")
	}
}
