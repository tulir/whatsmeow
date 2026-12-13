// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/util/optional"
	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/keys"
)

type envelopeStore struct {
	store.NoopStore
	session        []byte
	entry          *store.BufferedEvent
	lookup, insert EventBufferEnvelope
	fault          string
}

func (s *envelopeStore) IsTrustedIdentity(context.Context, string, [32]byte) (bool, error) {
	return true, nil
}

func (s *envelopeStore) GetSession(context.Context, string) ([]byte, error) {
	return s.session, nil
}

func (s *envelopeStore) PutSession(_ context.Context, _ string, data []byte) error {
	s.session = data
	return nil
}

func (s *envelopeStore) GetBufferedEvent(ctx context.Context, _ [32]byte) (*store.BufferedEvent, error) {
	s.lookup, _ = EventBufferEnvelopeFromContext(ctx)
	if s.fault == "lookup" {
		return nil, errors.New("lookup failed")
	}
	return s.entry, nil
}

func (s *envelopeStore) PutBufferedEvent(ctx context.Context, _ [32]byte, data []byte, ts time.Time) error {
	s.insert, _ = EventBufferEnvelopeFromContext(ctx)
	if s.fault == "insert" {
		return errors.New("insert failed")
	}
	s.entry = &store.BufferedEvent{Plaintext: data, ServerTime: ts}
	return nil
}

func (s *envelopeStore) DoDecryptionTxn(ctx context.Context, fn func(context.Context) error) error {
	if s.fault == "begin" {
		return errors.New("begin failed")
	}
	if err := fn(ctx); err != nil {
		return err
	}
	if s.fault == "commit" {
		return errors.New("commit failed")
	}
	return nil
}

func envelopeDevice(user string, s *envelopeStore) *store.Device {
	jid := types.NewJID(user, types.HiddenUserServer)
	dev := &store.Device{ID: &jid, IdentityKey: keys.NewKeyPair(), RegistrationID: 1}
	dev.SignedPreKey = dev.IdentityKey.CreateSignedPreKey(1)
	dev.SetAllStores(s)
	return dev
}

func encryptedEnvelope(t *testing.T, sender, receiver *store.Device, msg *waE2E.Message) waBinary.Node {
	t.Helper()
	ctx := t.Context()
	key := receiver.SignedPreKey
	bundle := prekey.NewBundle(receiver.RegistrationID, 0, optional.NewEmptyUint32(), key.KeyID,
		nil, ecc.NewDjbECPublicKey(*key.Pub), *key.Signature, receiver.GetIdentityKeyPair().PublicKey())
	body, err := proto.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	enc, _, err := NewClient(sender, nil).encryptMessageForDevice(ctx, body, *receiver.ID, bundle, waBinary.Attrs{"count": "3"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return waBinary.Node{
		Tag:     "message",
		Attrs:   waBinary.Attrs{"from": *sender.ID, "t": "1700000000", "id": "first", "category": "peer"},
		Content: []waBinary.Node{{Tag: "meta"}, *enc},
	}
}

func TestEventBufferEnvelope(t *testing.T) {
	for _, fault := range []string{"disabled", "success", "lookup", "begin", "insert", "commit"} {
		t.Run(fault, func(t *testing.T) {
			ctx := t.Context()
			s := &envelopeStore{fault: fault}
			receiver := envelopeDevice("123", s)
			sender := envelopeDevice("456", &envelopeStore{})
			node := encryptedEnvelope(t, sender, receiver, &waE2E.Message{Conversation: proto.String("fixture")})
			cli := NewClient(receiver, nil)
			cli.SynchronousAck = true
			cli.EnableDecryptedEventBuffer = fault == "disabled"
			cli.EnableEventBufferEnvelope = fault != "disabled"
			var callbacks int
			cli.AddEventHandlerWithSuccessStatus(func(evt any) bool {
				callbacks++
				if m, ok := evt.(*events.Message); !ok || m.Message.GetConversation() != "fixture" || s.entry == nil {
					t.Errorf("unexpected event before persistence: %T", evt)
				}
				return false
			})
			cli.handleEncryptedMessage(ctx, &node)
			if fault == "disabled" {
				if callbacks != 1 || s.lookup.Info.ID != "" || s.insert.Info.ID != "" {
					t.Fatal("legacy buffer behavior changed")
				}
				return
			}
			if s.lookup.Info.ID != "first" {
				t.Fatal("missing lookup envelope")
			}
			if fault != "success" {
				if callbacks != 0 {
					t.Fatal("storage failure reached event dispatch")
				}
				if (fault == "insert" || fault == "commit") && s.insert.Info.ID != "first" {
					t.Fatal("did not reach insert")
				}
				return
			}
			e := s.insert
			if callbacks != 1 || e.Info.ID != "first" || e.Info.Sender != *sender.ID || e.Info.Chat != *sender.ID ||
				e.Info.Category != "peer" || e.ChildIndex != 1 || e.Type != "pkmsg" || e.Version != 2 || e.RetryCount != 3 {
				t.Fatal("wrong persisted envelope")
			}
			node.Attrs["id"] = "second"
			cli.handleEncryptedMessage(ctx, &node)
			if callbacks != 2 || s.lookup.Info.ID != "second" || s.insert.Info.ID != "first" {
				t.Fatal("cache hit lost or overwrote envelope")
			}
		})
	}
}

func TestEnvelopePreservesDecryptionErrors(t *testing.T) {
	cli := NewClient(envelopeDevice("123", &envelopeStore{}), nil)
	cli.EnableEventBufferEnvelope = true
	failure := errors.New("decryption failed")
	_, _, err := cli.bufferedDecrypt(t.Context(), []byte("fixture"), time.Now(), func(context.Context) ([]byte, error) {
		return nil, failure
	})
	if !errors.Is(err, failure) || errors.Is(err, ErrEventBufferDB) {
		t.Fatal("decryption failure became a storage error")
	}
}
