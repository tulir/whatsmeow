// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// IsBufferedDistribution recognizes only an unwrapped, standalone group setup
// child. Application content and unknown fields must not be acknowledged as setup.
func IsBufferedDistribution(env EventBufferEnvelope, m *waE2E.Message) bool {
	i := env.Info
	k := m.GetSenderKeyDistributionMessage()
	if k == nil || (env.Type != "pkmsg" && env.Type != "msg") || i.Edit != "" || i.Sender.IsEmpty() {
		return false
	}
	if !i.IsGroup || (i.Chat.Server != types.GroupServer && i.Chat != types.StatusBroadcastJID) || k.GetGroupID() != i.Chat.String() {
		return false
	}
	if len(k.GetAxolotlSenderKeyDistributionMessage()) == 0 || len(k.ProtoReflect().GetUnknown()) != 0 {
		return false
	}
	want := &waE2E.Message{SenderKeyDistributionMessage: k}
	if c := m.MessageContextInfo; c != nil {
		want.MessageContextInfo = &waE2E.MessageContextInfo{DeviceListMetadata: c.DeviceListMetadata, DeviceListMetadataVersion: c.DeviceListMetadataVersion}
	}
	return proto.Equal(m, want)
}

var ErrBufferedDistribution = errors.New("could not restore buffered distribution into an empty session")

// RestoreBufferedDistribution finishes an interrupted SDK setup without a
// connection. The caller must hold exclusive device ownership and pass the
// same transaction used to acknowledge the authenticated buffered child.
// Roll back on any error. Never use this to update an existing session.
func RestoreBufferedDistribution(ctx context.Context, keys store.SenderKeyStore, env EventBufferEnvelope, raw *waE2E.Message) error {
	if keys == nil || !IsBufferedDistribution(env, raw) {
		return ErrBufferedDistribution
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	isolated := &restoreSenderStore{SenderKeyStore: keys}
	cli := NewClient(&store.Device{SenderKeys: isolated}, nil)
	if !cli.processProtocolParts(ctx, &env.Info, raw) || !isolated.written {
		return ErrBufferedDistribution
	}
	return ctx.Err()
}

type restoreSenderStore struct {
	store.SenderKeyStore
	written bool
}

func (s *restoreSenderStore) PutSenderKey(ctx context.Context, chat, sender string, data []byte) error {
	old, err := s.GetSenderKey(ctx, chat, sender)
	if err != nil || old != nil || s.written {
		return ErrBufferedDistribution
	}
	if err = s.SenderKeyStore.PutSenderKey(ctx, chat, sender, data); err != nil {
		return err
	}
	s.written = true
	return nil
}
