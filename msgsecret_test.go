// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type memMsgSecretKey struct {
	chat types.JID
	id   types.MessageID
}

type memMsgSecretEntry struct {
	sender types.JID
	secret []byte
}

type memMsgSecretStore struct {
	entries map[memMsgSecretKey]memMsgSecretEntry
}

func newMemMsgSecretStore() *memMsgSecretStore {
	return &memMsgSecretStore{
		entries: make(map[memMsgSecretKey]memMsgSecretEntry),
	}
}

func (m *memMsgSecretStore) PutMessageSecrets(_ context.Context, inserts []store.MessageSecretInsert) error {
	for _, ins := range inserts {
		m.entries[memMsgSecretKey{chat: ins.Chat, id: ins.ID}] = memMsgSecretEntry{
			sender: ins.Sender,
			secret: append([]byte(nil), ins.Secret...),
		}
	}
	return nil
}

func (m *memMsgSecretStore) PutMessageSecret(_ context.Context, chat, sender types.JID, id types.MessageID, secret []byte) error {
	m.entries[memMsgSecretKey{chat: chat, id: id}] = memMsgSecretEntry{
		sender: sender,
		secret: append([]byte(nil), secret...),
	}
	return nil
}

func (m *memMsgSecretStore) GetMessageSecret(_ context.Context, chat, _ types.JID, id types.MessageID) ([]byte, types.JID, error) {
	entry, ok := m.entries[memMsgSecretKey{chat: chat, id: id}]
	if !ok {
		return nil, types.EmptyJID, nil
	}
	return append([]byte(nil), entry.secret...), entry.sender, nil
}

func newTestMsgSecretClient(ownPN, ownLID types.JID, secrets *memMsgSecretStore) *Client {
	return &Client{
		Store: &store.Device{
			ID:         &ownPN,
			LID:        ownLID,
			MsgSecrets: secrets,
		},
	}
}

func TestDecryptSecretEncryptedMessageNilType(t *testing.T) {
	cli := newTestMsgSecretClient(
		types.NewJID("1234567890", types.DefaultUserServer),
		types.NewJID("1111111111", types.HiddenUserServer),
		newMemMsgSecretStore(),
	)

	evt := &events.Message{
		Message: &waE2E.Message{
			SecretEncryptedMessage: &waE2E.SecretEncryptedMessage{},
		},
	}

	msg, err := cli.DecryptSecretEncryptedMessage(context.Background(), evt)
	if err == nil {
		t.Fatal("expected error for nil SecretEncType, got nil")
	}
	if msg != nil {
		t.Fatalf("expected nil message on error, got %v", msg)
	}
	if !strings.Contains(err.Error(), "unsupported secret enc type: UNKNOWN") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEncryptReactionDoesNotMutateInput(t *testing.T) {
	ctx := context.Background()
	ownPN := types.NewJID("1234567890", types.DefaultUserServer)
	ownLID := types.NewJID("1111111111", types.HiddenUserServer)
	chat := types.NewJID("120363000000000001", types.GroupServer)
	origSender := types.NewJID("2222222222", types.HiddenUserServer)
	origID := types.MessageID("ORIG_MSG_1")
	secret := bytes.Repeat([]byte{0x42}, 32)

	secrets := newMemMsgSecretStore()
	if err := secrets.PutMessageSecret(ctx, chat, origSender, origID, secret); err != nil {
		t.Fatalf("PutMessageSecret: %v", err)
	}
	cli := newTestMsgSecretClient(ownPN, ownLID, secrets)

	rootInfo := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:    chat,
			Sender:  origSender,
			IsGroup: true,
		},
		ID: origID,
	}
	origKey := &waCommon.MessageKey{
		RemoteJID:   new(chat.String()),
		Participant: new(origSender.String()),
		FromMe:      new(false),
		ID:          new(origID),
	}
	reaction := &waE2E.ReactionMessage{
		Key:  origKey,
		Text: new("👍"),
	}

	enc, err := cli.EncryptReaction(ctx, rootInfo, reaction)
	if err != nil {
		t.Fatalf("EncryptReaction: %v", err)
	}
	if reaction.Key != origKey {
		t.Fatalf("EncryptReaction mutated caller's reaction.Key: got %v, want %v", reaction.Key, origKey)
	}
	if enc.TargetMessageKey != origKey {
		t.Fatalf("unexpected TargetMessageKey: got %v, want %v", enc.TargetMessageKey, origKey)
	}

	// Verify a second call with the same reaction still preserves TargetMessageKey.
	enc2, err := cli.EncryptReaction(ctx, rootInfo, reaction)
	if err != nil {
		t.Fatalf("second EncryptReaction: %v", err)
	}
	if enc2.TargetMessageKey != origKey {
		t.Fatalf("second EncryptReaction lost TargetMessageKey: got %v, want %v", enc2.TargetMessageKey, origKey)
	}

	// Round-trip decrypt and verify Key was stripped from the encrypted payload.
	decrypted, err := cli.DecryptReaction(ctx, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:    chat,
				Sender:  ownLID,
				IsGroup: true,
			},
			ID: "REACTION_1",
		},
		Message: &waE2E.Message{
			EncReactionMessage: enc,
		},
	})
	if err != nil {
		t.Fatalf("DecryptReaction: %v", err)
	}
	if decrypted.GetText() != "👍" {
		t.Fatalf("unexpected decrypted reaction text: %q", decrypted.GetText())
	}
	if decrypted.Key != nil {
		t.Fatalf("expected decrypted reaction Key to be nil, got %v", decrypted.Key)
	}

	// Nil reaction should not panic.
	encNil, err := cli.EncryptReaction(ctx, rootInfo, nil)
	if err != nil {
		t.Fatalf("EncryptReaction(nil): %v", err)
	}
	if encNil.TargetMessageKey != nil {
		t.Fatalf("expected nil TargetMessageKey for nil reaction, got %v", encNil.TargetMessageKey)
	}
}

func TestGetOrigSenderFromKeyPreservesParseError(t *testing.T) {
	groupMsg := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:    types.NewJID("120363000000000001", types.GroupServer),
				Sender:  types.NewJID("1111111111", types.HiddenUserServer),
				IsGroup: true,
			},
		},
	}

	t.Run("invalid participant JID preserves ParseJID error", func(t *testing.T) {
		_, err := getOrigSenderFromKey(groupMsg, &waCommon.MessageKey{
			Participant: new("12345:notanumber@invalid.server"),
		})
		if err == nil {
			t.Fatal("expected error for invalid participant JID")
		}
		if !errors.Is(err, strconv.ErrSyntax) {
			t.Fatalf("expected wrapped strconv.ErrSyntax from ParseJID, got: %v", err)
		}
		if strings.Contains(err.Error(), "unexpected server") {
			t.Fatalf("ParseJID error was overwritten with 'unexpected server': %v", err)
		}
	})

	t.Run("valid JID with non-user server returns unexpected server", func(t *testing.T) {
		_, err := getOrigSenderFromKey(groupMsg, &waCommon.MessageKey{
			Participant: new("120363000000000001@g.us"),
		})
		if err == nil {
			t.Fatal("expected error for group JID as participant")
		}
		if !strings.Contains(err.Error(), "unexpected server") {
			t.Fatalf("expected 'unexpected server' error, got: %v", err)
		}
	})
}

func TestBuildPollVote(t *testing.T) {
	ctx := context.Background()
	ownPN := types.NewJID("1234567890", types.DefaultUserServer)
	ownLID := types.NewJID("1111111111", types.HiddenUserServer)
	chat := types.NewJID("120363000000000001", types.GroupServer)
	origSender := types.NewJID("2222222222", types.HiddenUserServer)
	origID := types.MessageID("POLL_1")

	secrets := newMemMsgSecretStore()
	cli := newTestMsgSecretClient(ownPN, ownLID, secrets)
	pollInfo := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:    chat,
			Sender:  origSender,
			IsGroup: true,
		},
		ID: origID,
	}

	t.Run("returns nil message on error", func(t *testing.T) {
		msg, err := cli.BuildPollVote(ctx, pollInfo, []string{"yes"})
		if !errors.Is(err, ErrOriginalMessageSecretNotFound) {
			t.Fatalf("expected ErrOriginalMessageSecretNotFound, got: %v", err)
		}
		if msg != nil {
			t.Fatalf("expected nil message on error, got: %v", msg)
		}
	})

	t.Run("round trip encrypt and decrypt", func(t *testing.T) {
		secret := bytes.Repeat([]byte{0x7a}, 32)
		if err := secrets.PutMessageSecret(ctx, chat, origSender, origID, secret); err != nil {
			t.Fatalf("PutMessageSecret: %v", err)
		}
		msg, err := cli.BuildPollVote(ctx, pollInfo, []string{"yes"})
		if err != nil {
			t.Fatalf("BuildPollVote: %v", err)
		}
		vote, err := cli.DecryptPollVote(ctx, &events.Message{
			Info: types.MessageInfo{
				MessageSource: types.MessageSource{
					Chat:    chat,
					Sender:  ownLID,
					IsGroup: true,
				},
				ID: "VOTE_1",
			},
			Message: msg,
		})
		if err != nil {
			t.Fatalf("DecryptPollVote: %v", err)
		}
		wantHashes := HashPollOptions([]string{"yes"})
		if len(vote.GetSelectedOptions()) != 1 || !bytes.Equal(vote.GetSelectedOptions()[0], wantHashes[0]) {
			t.Fatalf("unexpected decrypted poll vote options: %x", vote.GetSelectedOptions())
		}
	})
}
