package whatsmeow

import (
	"context"
	"testing"

	"go.mau.fi/libsignal/groups"
	"go.mau.fi/libsignal/protocol"
	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/instamadilloAddMessage"
	"go.mau.fi/whatsmeow/proto/instamadilloTransportPayload"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	"go.mau.fi/whatsmeow/proto/waMsgTransport"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type memorySenderKeyStore struct {
	keys map[string][]byte
}

func (m *memorySenderKeyStore) PutSenderKey(_ context.Context, group, user string, record []byte) error {
	if m.keys == nil {
		m.keys = make(map[string][]byte)
	}
	m.keys[group+"|"+user] = append([]byte(nil), record...)
	return nil
}

func (m *memorySenderKeyStore) GetSenderKey(_ context.Context, group, user string) ([]byte, error) {
	return m.keys[group+"|"+user], nil
}

func marshalFBTransport(t *testing.T, protocolPart *waMsgTransport.MessageTransport_Protocol) []byte {
	t.Helper()
	consumerBytes, err := proto.Marshal(&waConsumerApplication.ConsumerApplication{})
	if err != nil {
		t.Fatalf("marshal consumer app: %v", err)
	}
	appBytes, err := proto.Marshal(&waMsgApplication.MessageApplication{
		Payload: &waMsgApplication.MessageApplication_Payload{
			Content: &waMsgApplication.MessageApplication_Payload_SubProtocol{
				SubProtocol: &waMsgApplication.MessageApplication_SubProtocolPayload{
					SubProtocol: &waMsgApplication.MessageApplication_SubProtocolPayload_ConsumerMessage{
						ConsumerMessage: &waCommon.SubProtocol{
							Payload: consumerBytes,
							Version: proto.Int32(FBConsumerMessageVersion),
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal message application: %v", err)
	}
	raw, err := proto.Marshal(&waMsgTransport.MessageTransport{
		Payload: &waMsgTransport.MessageTransport_Payload{
			ApplicationPayload: &waCommon.SubProtocol{
				Payload: appBytes,
				Version: proto.Int32(waMsgTransport.FBMessageApplicationVersion),
			},
		},
		Protocol: protocolPart,
	})
	if err != nil {
		t.Fatalf("marshal message transport: %v", err)
	}
	return raw
}

func TestDecodeArmadilloPreservesTransport(t *testing.T) {
	groupID := "12345@g.us"
	protocolPart := &waMsgTransport.MessageTransport_Protocol{
		Ancillary: &waMsgTransport.MessageTransport_Protocol_Ancillary{
			Skdm: &waMsgTransport.MessageTransport_Protocol_Ancillary_SenderKeyDistributionMessage{
				GroupID:                             proto.String(groupID),
				AxolotlSenderKeyDistributionMessage: []byte{1, 2, 3},
			},
		},
		Integral: &waMsgTransport.MessageTransport_Protocol_Integral{
			DSM: &waMsgTransport.MessageTransport_Protocol_Integral_DeviceSentMessage{
				DestinationJID: proto.String(groupID),
			},
		},
	}

	t.Run("FB", func(t *testing.T) {
		raw := marshalFBTransport(t, protocolPart)
		dec, err := decodeArmadillo(raw)
		if err != nil {
			t.Fatalf("decodeArmadillo(FB) error: %v", err)
		}
		if dec.Transport == nil {
			t.Fatalf("expected dec.Transport to be non-nil")
		}
		if got := dec.Transport.GetProtocol().GetAncillary().GetSkdm().GetGroupID(); got != groupID {
			t.Fatalf("unexpected SKDM group ID: got %q, want %q", got, groupID)
		}
		if got := dec.Transport.GetProtocol().GetIntegral().GetDSM().GetDestinationJID(); got != groupID {
			t.Fatalf("unexpected DSM destination JID: got %q, want %q", got, groupID)
		}
		if dec.FBApplication == nil {
			t.Fatalf("expected dec.FBApplication to be non-nil")
		}
		if dec.Message == nil {
			t.Fatalf("expected dec.Message to be non-nil")
		}
	})

	t.Run("IG", func(t *testing.T) {
		igBytes, err := proto.Marshal(&instamadilloTransportPayload.TransportPayload{
			TransportPayload: &instamadilloTransportPayload.TransportPayload_Add{
				Add: &instamadilloAddMessage.AddMessagePayload{},
			},
		})
		if err != nil {
			t.Fatalf("marshal IG payload: %v", err)
		}
		raw, err := proto.Marshal(&waMsgTransport.MessageTransport{
			Payload: &waMsgTransport.MessageTransport_Payload{
				ApplicationPayload: &waCommon.SubProtocol{
					Payload: igBytes,
					Version: proto.Int32(waMsgTransport.IGMessageApplicationVersion),
				},
			},
			Protocol: protocolPart,
		})
		if err != nil {
			t.Fatalf("marshal IG transport: %v", err)
		}

		dec, err := decodeArmadillo(raw)
		if err != nil {
			t.Fatalf("decodeArmadillo(IG) error: %v", err)
		}
		if dec.Transport == nil {
			t.Fatalf("expected dec.Transport to be non-nil")
		}
		if got := dec.Transport.GetProtocol().GetAncillary().GetSkdm().GetGroupID(); got != groupID {
			t.Fatalf("unexpected SKDM group ID: got %q, want %q", got, groupID)
		}
		if dec.IGTransport == nil {
			t.Fatalf("expected dec.IGTransport to be non-nil")
		}
		if dec.Message == nil {
			t.Fatalf("expected dec.Message to be non-nil")
		}
	})

	t.Run("NoPayload", func(t *testing.T) {
		raw, err := proto.Marshal(&waMsgTransport.MessageTransport{
			Protocol: protocolPart,
		})
		if err != nil {
			t.Fatalf("marshal empty-payload transport: %v", err)
		}
		dec, err := decodeArmadillo(raw)
		if err != nil {
			t.Fatalf("decodeArmadillo(NoPayload) error: %v", err)
		}
		if dec.Transport == nil {
			t.Fatalf("expected dec.Transport to be non-nil")
		}
		if got := dec.Transport.GetProtocol().GetAncillary().GetSkdm().GetGroupID(); got != groupID {
			t.Fatalf("unexpected SKDM group ID: got %q, want %q", got, groupID)
		}
	})
}

func TestHandleDecryptedArmadilloProcessesPiggybackedSKDM(t *testing.T) {
	ctx := context.Background()
	groupJID := types.NewJID("12345", types.GroupServer)
	senderJID := types.NewJID("67890", types.DefaultUserServer)

	senderStore := &store.Device{
		SenderKeys: &memorySenderKeyStore{},
	}
	senderBuilder := groups.NewGroupSessionBuilder(senderStore, pbSerializer)
	senderKeyName := protocol.NewSenderKeyName(groupJID.String(), senderJID.SignalAddress())
	skdm, err := senderBuilder.Create(ctx, senderKeyName)
	if err != nil {
		t.Fatalf("create SKDM: %v", err)
	}

	raw := marshalFBTransport(t, &waMsgTransport.MessageTransport_Protocol{
		Ancillary: &waMsgTransport.MessageTransport_Protocol_Ancillary{
			Skdm: &waMsgTransport.MessageTransport_Protocol_Ancillary_SenderKeyDistributionMessage{
				GroupID:                             proto.String(groupJID.String()),
				AxolotlSenderKeyDistributionMessage: skdm.Serialize(),
			},
		},
	})

	receiverSenderKeys := &memorySenderKeyStore{}
	receiverStore := &store.Device{
		SenderKeys: receiverSenderKeys,
	}
	cli := NewClient(receiverStore, waLog.Noop)

	var dispatched *events.FBMessage
	cli.AddEventHandler(func(evt any) {
		if fbMsg, ok := evt.(*events.FBMessage); ok {
			dispatched = fbMsg
		}
	})

	info := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:    groupJID,
			Sender:  senderJID,
			IsGroup: true,
		},
		ID: "test-msg-id",
	}

	handlerFailed, protobufFailed := cli.handleDecryptedArmadillo(ctx, info, raw, 0)
	if handlerFailed || protobufFailed {
		t.Fatalf("unexpected failure flags: handlerFailed=%v protobufFailed=%v", handlerFailed, protobufFailed)
	}

	stored, err := receiverSenderKeys.GetSenderKey(ctx, groupJID.String(), senderJID.SignalAddress().String())
	if err != nil {
		t.Fatalf("GetSenderKey error: %v", err)
	}
	if len(stored) == 0 {
		t.Fatalf("expected piggybacked SKDM to be stored in SenderKeys")
	}

	if dispatched == nil {
		t.Fatalf("expected *events.FBMessage to be dispatched")
	}
	if dispatched.Transport == nil {
		t.Fatalf("expected dispatched FBMessage.Transport to be non-nil")
	}
	if dispatched.FBApplication == nil {
		t.Fatalf("expected dispatched FBMessage.FBApplication to be non-nil")
	}
}
