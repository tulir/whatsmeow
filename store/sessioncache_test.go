// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package store

import (
	"context"
	"maps"
	"sync"
	"testing"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/chain"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/state/record"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

type memorySessionStore struct {
	mu              sync.Mutex
	sessions        map[string][]byte
	hasSessionCalls int
	putSessionCalls int
	putManyCalls    int
}

func newMemorySessionStore() *memorySessionStore {
	return &memorySessionStore{
		sessions: make(map[string][]byte),
	}
}

func (m *memorySessionStore) GetSession(_ context.Context, address string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[address], nil
}

func (m *memorySessionStore) HasSession(_ context.Context, address string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hasSessionCalls++
	_, ok := m.sessions[address]
	return ok, nil
}

func (m *memorySessionStore) GetManySessions(_ context.Context, addresses []string) (map[string][]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string][]byte, len(addresses))
	for _, addr := range addresses {
		out[addr] = m.sessions[addr]
	}
	return out, nil
}

func (m *memorySessionStore) PutSession(_ context.Context, address string, session []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.putSessionCalls++
	m.sessions[address] = session
	return nil
}

func (m *memorySessionStore) PutManySessions(_ context.Context, sessions map[string][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.putManyCalls++
	maps.Copy(m.sessions, sessions)
	return nil
}

func (m *memorySessionStore) DeleteAllSessions(_ context.Context, _ string) error { return nil }
func (m *memorySessionStore) DeleteSession(_ context.Context, address string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, address)
	return nil
}
func (m *memorySessionStore) MigratePNToLID(_ context.Context, _, _ types.JID) error { return nil }

func newTestSessionRecord(t *testing.T) *record.Session {
	t.Helper()
	localKP := keys.NewKeyPair()
	remoteKP := keys.NewKeyPair()
	ratchetKP := keys.NewKeyPair()
	baseKP := keys.NewKeyPair()
	localPub := identity.NewKey(ecc.NewDjbECPublicKey(*localKP.Pub)).Serialize()
	remotePub := identity.NewKey(ecc.NewDjbECPublicKey(*remoteKP.Pub)).Serialize()
	ratchetPub := ecc.NewDjbECPublicKey(*ratchetKP.Pub).Serialize()
	basePub := ecc.NewDjbECPublicKey(*baseKP.Pub).Serialize()
	state, err := record.NewStateFromStructure(&record.StateStructure{
		SessionVersion:       3,
		LocalIdentityPublic:  localPub,
		RemoteIdentityPublic: remotePub,
		RootKey:              make([]byte, 32),
		SenderBaseKey:        basePub,
		SenderChain: &record.ChainStructure{
			SenderRatchetKeyPublic:  ratchetPub,
			SenderRatchetKeyPrivate: ratchetKP.Priv[:],
			ChainKey: &chain.KeyStructure{
				Index: 0,
				Key:   make([]byte, 32),
			},
		},
	}, SignalProtobufSerializer.State)
	if err != nil {
		t.Fatalf("NewStateFromStructure failed: %v", err)
	}
	return record.NewSessionFromState(state, SignalProtobufSerializer.Session)
}

func TestContainsSessionUsesSessionCache(t *testing.T) {
	ctx := context.Background()
	backing := newMemorySessionStore()

	existingAddr := protocol.NewSignalAddress("1111111111", 0)
	missingAddr := protocol.NewSignalAddress("2222222222", 0)
	uncachedAddr := protocol.NewSignalAddress("3333333333", 0)

	existingRec := newTestSessionRecord(t)
	backing.sessions[existingAddr.String()] = existingRec.Serialize()
	backing.sessions[uncachedAddr.String()] = existingRec.Serialize()

	dev := &Device{Sessions: backing}

	existing, cachedCtx, err := dev.WithCachedSessions(ctx, []string{existingAddr.String(), missingAddr.String()})
	if err != nil {
		t.Fatalf("WithCachedSessions failed: %v", err)
	}
	if !existing[existingAddr.String()] || existing[missingAddr.String()] {
		t.Fatalf("unexpected existing map: %#v", existing)
	}

	// Prefetched existing session should be served from cache without hitting backing HasSession.
	has, err := dev.ContainsSession(cachedCtx, existingAddr)
	if err != nil {
		t.Fatalf("ContainsSession(existing) failed: %v", err)
	}
	if !has {
		t.Fatalf("expected ContainsSession(existing) to be true")
	}
	if backing.hasSessionCalls != 0 {
		t.Fatalf("expected 0 backing HasSession calls for prefetched existing session, got %d", backing.hasSessionCalls)
	}

	// Prefetched missing session should also be served from cache without hitting backing HasSession.
	has, err = dev.ContainsSession(cachedCtx, missingAddr)
	if err != nil {
		t.Fatalf("ContainsSession(missing) failed: %v", err)
	}
	if has {
		t.Fatalf("expected ContainsSession(missing) to be false")
	}
	if backing.hasSessionCalls != 0 {
		t.Fatalf("expected 0 backing HasSession calls for prefetched missing session, got %d", backing.hasSessionCalls)
	}

	// Storing a new session into the cache should make ContainsSession return true before flushing.
	newRec := newTestSessionRecord(t)
	if err := dev.StoreSession(cachedCtx, missingAddr, newRec); err != nil {
		t.Fatalf("StoreSession(missing) failed: %v", err)
	}
	has, err = dev.ContainsSession(cachedCtx, missingAddr)
	if err != nil {
		t.Fatalf("ContainsSession(stored in cache) failed: %v", err)
	}
	if !has {
		t.Fatalf("expected ContainsSession to return true for session stored in cache before PutCachedSessions")
	}
	if backing.hasSessionCalls != 0 {
		t.Fatalf("expected 0 backing HasSession calls for cached stored session, got %d", backing.hasSessionCalls)
	}

	// Uncached address should fall back to the backing store.
	has, err = dev.ContainsSession(cachedCtx, uncachedAddr)
	if err != nil {
		t.Fatalf("ContainsSession(uncached) failed: %v", err)
	}
	if !has {
		t.Fatalf("expected ContainsSession(uncached) to be true via backing store")
	}
	if backing.hasSessionCalls != 1 {
		t.Fatalf("expected 1 backing HasSession call for uncached address, got %d", backing.hasSessionCalls)
	}

	// Flushing writes the dirty session and clears the cache; subsequent checks hit the backing store.
	if err := dev.PutCachedSessions(cachedCtx); err != nil {
		t.Fatalf("PutCachedSessions failed: %v", err)
	}
	if backing.putManyCalls != 1 {
		t.Fatalf("expected 1 PutManySessions call, got %d", backing.putManyCalls)
	}
	has, err = dev.ContainsSession(cachedCtx, missingAddr)
	if err != nil {
		t.Fatalf("ContainsSession(after flush) failed: %v", err)
	}
	if !has {
		t.Fatalf("expected ContainsSession(after flush) to be true")
	}
	if backing.hasSessionCalls != 2 {
		t.Fatalf("expected 2 backing HasSession calls after cache clear, got %d", backing.hasSessionCalls)
	}
}

func TestContainsSessionWithoutCache(t *testing.T) {
	ctx := context.Background()
	backing := newMemorySessionStore()
	addr := protocol.NewSignalAddress("4444444444", 0)
	dev := &Device{Sessions: backing}

	has, err := dev.ContainsSession(ctx, addr)
	if err != nil {
		t.Fatalf("ContainsSession failed: %v", err)
	}
	if has {
		t.Fatalf("expected false for absent session")
	}
	if backing.hasSessionCalls != 1 {
		t.Fatalf("expected 1 backing HasSession call, got %d", backing.hasSessionCalls)
	}
}
