package whatsmeow

import (
	"math"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestParseWebMessageOutOfRangeTimestamp(t *testing.T) {
	ownID := types.NewJID("15550001111", types.DefaultUserServer)
	cli := NewClient(&store.Device{ID: &ownID}, waLog.Noop)
	epoch := time.Unix(0, 0)
	for _, ts := range []uint64{1 << 63, math.MaxInt64 + 1, math.MaxUint64} {
		webMsg := &waWeb.WebMessageInfo{
			Key: &waCommon.MessageKey{
				RemoteJID: proto.String("15550002222@s.whatsapp.net"),
				FromMe:    proto.Bool(false),
				ID:        proto.String("ABC"),
			},
			MessageTimestamp: proto.Uint64(ts),
		}
		evt, err := cli.ParseWebMessage(types.EmptyJID, webMsg)
		if err != nil {
			t.Fatalf("ts=%d: %v", ts, err)
		}
		if !evt.Info.Timestamp.Equal(epoch) {
			t.Errorf("out-of-range message timestamp %d = %v, want epoch", ts, evt.Info.Timestamp)
		}
	}
}

func TestParseWebMessageValidTimestamp(t *testing.T) {
	ownID := types.NewJID("15550001111", types.DefaultUserServer)
	cli := NewClient(&store.Device{ID: &ownID}, waLog.Noop)
	for _, ts := range []uint64{0, 1700000000, math.MaxInt64} {
		webMsg := &waWeb.WebMessageInfo{
			Key: &waCommon.MessageKey{
				RemoteJID: proto.String("15550002222@s.whatsapp.net"),
				FromMe:    proto.Bool(false),
				ID:        proto.String("ABC"),
			},
			MessageTimestamp: proto.Uint64(ts),
		}
		evt, err := cli.ParseWebMessage(types.EmptyJID, webMsg)
		if err != nil {
			t.Fatalf("ts=%d: %v", ts, err)
		}
		if evt.Info.Timestamp.Unix() != int64(ts) {
			t.Errorf("message timestamp %d = %d", ts, evt.Info.Timestamp.Unix())
		}
	}
}

func TestParseWebMessageScheduledTimestamp(t *testing.T) {
	ownID := types.NewJID("15550001111", types.DefaultUserServer)
	cli := NewClient(&store.Device{ID: &ownID}, waLog.Noop)
	makeMsg := func(scheduled uint64) *waWeb.WebMessageInfo {
		return &waWeb.WebMessageInfo{
			Key: &waCommon.MessageKey{
				RemoteJID: proto.String("15550002222@s.whatsapp.net"),
				FromMe:    proto.Bool(true),
				ID:        proto.String("ABC"),
			},
			MessageTimestamp: proto.Uint64(1700000000),
			ScheduledMessageMetadata: &waWeb.ScheduledMessageMetadata{
				ScheduledTime: proto.Uint64(scheduled),
				RevealKeyID:   proto.String("reveal"),
				RevealKey:     make([]byte, 32),
			},
		}
	}
	evt, err := cli.ParseWebMessage(types.EmptyJID, makeMsg(1800000000))
	if err != nil {
		t.Fatal(err)
	}
	if evt.Info.MsgMetaInfo.ScheduledMessage == nil || evt.Info.MsgMetaInfo.ScheduledMessage.ScheduledTimestamp.Unix() != 1800000000 {
		t.Fatalf("valid scheduled timestamp not preserved: %+v", evt.Info.MsgMetaInfo.ScheduledMessage)
	}
	evt, err = cli.ParseWebMessage(types.EmptyJID, makeMsg(math.MaxUint64))
	if err != nil {
		t.Fatal(err)
	}
	if evt.Info.MsgMetaInfo.ScheduledMessage != nil {
		t.Errorf("out-of-range scheduled timestamp should be ignored, got %+v", evt.Info.MsgMetaInfo.ScheduledMessage)
	}
}
