package whatsmeow

import (
	"math"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
)

func TestPrivacyTokenFromHistoryValidTimestamps(t *testing.T) {
	user := types.NewJID("15550002222", types.DefaultUserServer)
	conv := &waHistorySync.Conversation{
		TcToken:                []byte("token"),
		TcTokenTimestamp:       proto.Uint64(1_700_000_000),
		TcTokenSenderTimestamp: proto.Uint64(1_700_000_100),
	}
	token, ok := privacyTokenFromHistory(user, conv)
	if !ok {
		t.Fatal("expected valid token to be kept")
	}
	if string(token.Token) != "token" || token.User != user {
		t.Fatalf("unexpected token identity: %+v", token)
	}
	if !token.Timestamp.Equal(time.Unix(1_700_000_000, 0)) {
		t.Errorf("timestamp = %v", token.Timestamp)
	}
	if !token.SenderTimestamp.Equal(time.Unix(1_700_000_100, 0)) {
		t.Errorf("sender timestamp = %v", token.SenderTimestamp)
	}

	max := &waHistorySync.Conversation{
		TcToken:                []byte("token"),
		TcTokenTimestamp:       proto.Uint64(math.MaxInt64),
		TcTokenSenderTimestamp: proto.Uint64(math.MaxInt64),
	}
	token, ok = privacyTokenFromHistory(user, max)
	if !ok {
		t.Fatal("expected MaxInt64 timestamps to be kept")
	}
	if !token.Timestamp.Equal(time.Unix(math.MaxInt64, 0)) || !token.SenderTimestamp.Equal(time.Unix(math.MaxInt64, 0)) {
		t.Errorf("MaxInt64 timestamps changed: %v %v", token.Timestamp, token.SenderTimestamp)
	}
}

func TestPrivacyTokenFromHistoryOutOfRangeTokenTimestamp(t *testing.T) {
	user := types.NewJID("15550002222", types.DefaultUserServer)
	for _, ts := range []uint64{1 << 63, math.MaxInt64 + 1, math.MaxUint64} {
		conv := &waHistorySync.Conversation{
			TcToken:                []byte("token"),
			TcTokenTimestamp:       proto.Uint64(ts),
			TcTokenSenderTimestamp: proto.Uint64(1_700_000_100),
		}
		if _, ok := privacyTokenFromHistory(user, conv); ok {
			t.Errorf("out-of-range token timestamp %d was kept", ts)
		}
	}
}

func TestPrivacyTokenFromHistoryOutOfRangeSenderTimestamp(t *testing.T) {
	user := types.NewJID("15550002222", types.DefaultUserServer)
	for _, ts := range []uint64{1 << 63, math.MaxInt64 + 1, math.MaxUint64} {
		conv := &waHistorySync.Conversation{
			TcToken:                []byte("token"),
			TcTokenTimestamp:       proto.Uint64(1_700_000_000),
			TcTokenSenderTimestamp: proto.Uint64(ts),
		}
		token, ok := privacyTokenFromHistory(user, conv)
		if !ok {
			t.Fatalf("valid token timestamp dropped because sender timestamp %d is out of range", ts)
		}
		if !token.Timestamp.Equal(time.Unix(1_700_000_000, 0)) {
			t.Errorf("timestamp = %v", token.Timestamp)
		}
		if !token.SenderTimestamp.IsZero() {
			t.Errorf("out-of-range sender timestamp %d = %v, want unset", ts, token.SenderTimestamp)
		}
	}
}
