// Copyright (c) 2022 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type QRChannelItem struct {
	// The type of event, "code" for new QR codes (see Code field) and "error" for pairing errors (see Error) field.
	// For non-code/error events, you can just compare the whole item to the event variables (like QRChannelSuccess).
	Event string
	// If the item is a pair error, then this field contains the error message.
	Error error
	// If the item is a new code, then this field contains the raw data.
	Code string
	// The timeout after which the next code will be sent down the channel.
	Timeout time.Duration

	PasskeyRequest      *events.PairPasskeyRequest
	PasskeyConfirmation *events.PairPasskeyConfirmation
}

const QRChannelEventCode = "code"
const QRChannelEventError = "error"
const QRChannelEventPasskeyRequest = "passkey-request"
const QRChannelEventPasskeyResponse = "passkey-confirmation"

// Possible final items in the QR channel. In addition to these, an `error` event may be emitted,
// in which case the Error field will have the error that occurred during pairing.
var (
	// QRChannelSuccess is emitted from GetQRChannel when the pairing is successful.
	QRChannelSuccess = QRChannelItem{Event: "success"}
	// QRChannelTimeout is emitted from GetQRChannel if the socket gets disconnected by the server before the pairing is successful.
	QRChannelTimeout = QRChannelItem{Event: "timeout"}
	// QRChannelErrUnexpectedEvent is emitted from GetQRChannel if an unexpected connection event is received,
	// as that likely means that the pairing has already happened before the channel was set up.
	QRChannelErrUnexpectedEvent = QRChannelItem{Event: "err-unexpected-state"}
	// QRChannelClientOutdated is emitted from GetQRChannel if events.ClientOutdated is received.
	QRChannelClientOutdated = QRChannelItem{Event: "err-client-outdated"}
	// QRChannelScannedWithoutMultidevice is emitted from GetQRChannel if events.QRScannedWithoutMultidevice is received.
	QRChannelScannedWithoutMultidevice = QRChannelItem{Event: "err-scanned-without-multidevice"}
)

type qrChannel struct {
	sync.Mutex
	cli       *Client
	log       waLog.Logger
	ctx       context.Context
	handlerID uint32
	closed    atomic.Bool
	output    chan<- QRChannelItem
	stopQRs   chan struct{}
	rotateAdv chan *events.RotateADVSecret
}

// finish marks the channel as closed, optionally sends a final item and then closes the output channel.
// It returns false if the channel was already closed, in which case nothing is sent.
func (qrc *qrChannel) finish(final *QRChannelItem) bool {
	qrc.Lock()
	defer qrc.Unlock()
	if qrc.closed.Swap(true) {
		return false
	}
	close(qrc.stopQRs)
	if final != nil {
		select {
		case qrc.output <- *final:
		default:
			qrc.log.Warnf("Output channel didn't accept final item %s, dropping it", final.Event)
		}
	}
	close(qrc.output)
	return true
}

// send writes a non-terminal item to the output channel unless it's closed.
// The item is dropped if the output buffer is full, so the lock is never held for long.
func (qrc *qrChannel) send(item QRChannelItem) (sent, closed bool) {
	qrc.Lock()
	defer qrc.Unlock()
	if qrc.closed.Load() {
		return false, true
	}
	select {
	case qrc.output <- item:
		return true, false
	default:
		return false, false
	}
}

func (qrc *qrChannel) sendOrWarn(item QRChannelItem) {
	sent, closed := qrc.send(item)
	if closed {
		qrc.log.Debugf("Dropping item %s, channel is closed", item.Event)
	} else if !sent {
		qrc.log.Warnf("Output channel didn't accept item %s", item.Event)
	}
}

func (qrc *qrChannel) emitQRs(codes []string) {
	var nextCode string
	for {
		if len(codes) == 0 {
			if qrc.finish(&QRChannelTimeout) {
				qrc.log.Debugf("Ran out of QR codes, closing channel with status %s and disconnecting client", QRChannelTimeout.Event)
				go qrc.cli.RemoveEventHandler(qrc.handlerID)
				qrc.cli.Disconnect()
			} else {
				qrc.log.Debugf("Ran out of QR codes, but channel is already closed")
			}
			return
		} else if qrc.closed.Load() {
			qrc.log.Debugf("QR code channel is closed, exiting QR emitter")
			return
		}
		timeout := 20 * time.Second
		if len(codes) == 6 {
			timeout = 60 * time.Second
		}
		nextCode, codes = codes[0], codes[1:]
		qrc.log.Debugf("Emitting QR code %s", nextCode)
		sent, closed := qrc.send(QRChannelItem{Code: nextCode, Timeout: timeout, Event: QRChannelEventCode})
		if closed {
			qrc.log.Debugf("QR code channel is closed, exiting QR emitter")
			return
		} else if !sent {
			qrc.log.Debugf("Output channel didn't accept code, exiting QR emitter")
			if qrc.finish(nil) {
				go qrc.cli.RemoveEventHandler(qrc.handlerID)
				qrc.cli.Disconnect()
			}
			return
		}
		select {
		case <-time.After(timeout):
		case <-qrc.stopQRs:
			qrc.log.Debugf("Got signal to stop QR emitter")
			return
		case <-qrc.cli.expectedDisconnect.GetChan():
			qrc.log.Debugf("Client is expected to disconnect, stopping QR emitter")
			return
		case rot := <-qrc.rotateAdv:
			qrc.log.Debugf("Rotating ADV secrets in remaining QR codes")
			newCodes := make([]string, len(codes)+1)
			newCodes[0] = strings.Replace(nextCode, rot.OldSecret, rot.NewSecret, 1)
			for i, code := range codes {
				newCodes[i+1] = strings.Replace(code, rot.OldSecret, rot.NewSecret, 1)
			}
			codes = newCodes
		case <-qrc.ctx.Done():
			qrc.log.Debugf("Context is done, stopping QR emitter")
			if qrc.finish(nil) {
				go qrc.cli.RemoveEventHandler(qrc.handlerID)
				qrc.cli.Disconnect()
			}
			return
		}
	}
}

func (qrc *qrChannel) handleEvent(rawEvt any) {
	if qrc.closed.Load() {
		qrc.log.Debugf("Dropping event of type %T, channel is closed", rawEvt)
		return
	}
	var outputType QRChannelItem
	switch evt := rawEvt.(type) {
	case *events.QR:
		qrc.log.Debugf("Received QR code event, starting to emit codes to channel")
		go qrc.emitQRs(slices.Clone(evt.Codes))
		return
	case *events.RotateADVSecret:
		select {
		case qrc.rotateAdv <- evt:
		default:
			qrc.log.Warnf("Rotate ADV channel didn't accept event")
		}
		return
	case *events.QRScannedWithoutMultidevice:
		qrc.log.Debugf("QR code scanned without multidevice enabled")
		qrc.sendOrWarn(QRChannelScannedWithoutMultidevice)
		return
	case *events.PairPasskeyRequest:
		qrc.sendOrWarn(QRChannelItem{
			Event:          QRChannelEventPasskeyRequest,
			PasskeyRequest: evt,
		})
		return
	case *events.PairPasskeyConfirmation:
		if evt.SkipHandoffUX {
			qrc.log.Debugf("Sending automatic passkey confirmation")
			err := qrc.cli.SendPasskeyConfirmation(qrc.ctx)
			if err != nil {
				qrc.sendOrWarn(QRChannelItem{
					Event: QRChannelEventError,
					Error: fmt.Errorf("failed to send passkey confirmation automatically: %w", err),
				})
			}
		} else {
			qrc.sendOrWarn(QRChannelItem{
				Event:               QRChannelEventPasskeyResponse,
				PasskeyConfirmation: evt,
			})
		}
		return
	case *events.PairPasskeyError:
		qrc.sendOrWarn(QRChannelItem{
			Event: QRChannelEventError,
			Error: evt.Error,
		})
		return
	case *events.ClientOutdated:
		outputType = QRChannelClientOutdated
	case *events.PairSuccess:
		outputType = QRChannelSuccess
	case *events.PairError:
		outputType = QRChannelItem{
			Event: QRChannelEventError,
			Error: evt.Error,
		}
	case *events.Disconnected:
		outputType = QRChannelTimeout
	case *events.Connected, *events.ConnectFailure, *events.LoggedOut, *events.TemporaryBan:
		outputType = QRChannelErrUnexpectedEvent
	default:
		return
	}
	if qrc.finish(&outputType) {
		qrc.log.Debugf("Closed channel with status %+v", outputType)
		// Has to be done in background because otherwise there's a deadlock with eventHandlersLock
		go qrc.cli.RemoveEventHandler(qrc.handlerID)
	} else {
		qrc.log.Debugf("Got status %+v, but channel is already closed", outputType)
	}
}

// GetQRChannel returns a channel that automatically outputs a new QR code when the previous one expires.
//
// This must be called *before* Connect(). It will then listen to all the relevant events from the client.
//
// The last value to be emitted will be a special event like "success", "timeout" or another error code
// depending on the result of the pairing. The channel will be closed immediately after one of those.
func (cli *Client) GetQRChannel(ctx context.Context) (<-chan QRChannelItem, error) {
	if cli == nil {
		return nil, ErrClientIsNil
	} else if cli.IsConnected() {
		return nil, ErrQRAlreadyConnected
	} else if cli.Store.ID != nil {
		return nil, ErrQRStoreContainsID
	}
	ch := make(chan QRChannelItem, 8)
	qrc := qrChannel{
		output:    ch,
		stopQRs:   make(chan struct{}),
		rotateAdv: make(chan *events.RotateADVSecret, 4),
		cli:       cli,
		log:       cli.Log.Sub("QRChannel"),
		ctx:       ctx,
	}
	qrc.handlerID = cli.AddEventHandler(qrc.handleEvent)
	return ch, nil
}
