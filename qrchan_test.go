// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func newTestQRChannel(t *testing.T, ctx context.Context) (*qrChannel, chan QRChannelItem) {
	t.Helper()
	cli := NewClient(&store.Device{}, waLog.Noop)
	ch := make(chan QRChannelItem, 8)
	qrc := &qrChannel{
		output:    ch,
		stopQRs:   make(chan struct{}),
		rotateAdv: make(chan *events.RotateADVSecret, 4),
		cli:       cli,
		log:       cli.Log.Sub("QRChannel"),
		ctx:       ctx,
	}
	qrc.handlerID = cli.AddEventHandler(qrc.handleEvent)
	return qrc, ch
}

func drain(t *testing.T, ch <-chan QRChannelItem) []QRChannelItem {
	t.Helper()
	var items []QRChannelItem
	timeout := time.After(5 * time.Second)
	for {
		select {
		case item, ok := <-ch:
			if !ok {
				return items
			}
			items = append(items, item)
		case <-timeout:
			t.Fatal("timed out waiting for output channel to close")
		}
	}
}

func TestQRChannel_DuplicateTerminalEvents(t *testing.T) {
	qrc, ch := newTestQRChannel(t, context.Background())
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				qrc.handleEvent(&events.PairSuccess{})
			} else {
				qrc.handleEvent(&events.Disconnected{})
			}
		}(i)
	}
	wg.Wait()
	items := drain(t, ch)
	if len(items) != 1 {
		t.Fatalf("expected exactly one final item, got %d: %+v", len(items), items)
	}
	if items[0].Event != QRChannelSuccess.Event && items[0].Event != QRChannelTimeout.Event {
		t.Fatalf("unexpected final item %+v", items[0])
	}
}

func TestQRChannel_TerminalEventAfterEmitterClosed(t *testing.T) {
	qrc, ch := newTestQRChannel(t, context.Background())
	qrc.emitQRs(nil)
	qrc.handleEvent(&events.PairSuccess{})
	items := drain(t, ch)
	if len(items) != 1 || items[0].Event != QRChannelTimeout.Event {
		t.Fatalf("expected only timeout item, got %+v", items)
	}
}

func TestQRChannel_ConcurrentEmitAndTerminal(t *testing.T) {
	for range 50 {
		qrc, ch := newTestQRChannel(t, context.Background())
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); qrc.emitQRs([]string{"a", "b", "c"}) }()
		go func() { defer wg.Done(); qrc.emitQRs(nil) }()
		go func() { defer wg.Done(); qrc.handleEvent(&events.PairSuccess{}) }()
		wg.Wait()
		items := drain(t, ch)
		if len(items) == 0 {
			t.Fatal("expected at least a final item")
		}
		last := items[len(items)-1]
		if last.Event != QRChannelSuccess.Event && last.Event != QRChannelTimeout.Event {
			t.Fatalf("expected last item to be success or timeout, got %+v", items)
		}
		for _, item := range items[:len(items)-1] {
			if item.Event != QRChannelEventCode {
				t.Fatalf("expected earlier items to be codes, got %+v", items)
			}
		}
	}
}

func TestQRChannel_EmitQRsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	qrc, ch := newTestQRChannel(t, ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		qrc.emitQRs([]string{"a", "b", "c"})
	}()
	select {
	case item := <-ch:
		if item.Event != QRChannelEventCode || item.Code != "a" {
			t.Fatalf("unexpected first item %+v", item)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first code")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("emitQRs didn't return after context cancel")
	}
	if items := drain(t, ch); len(items) != 0 {
		t.Fatalf("expected no more items, got %+v", items)
	}
	// Further terminal events must not panic.
	qrc.handleEvent(&events.PairSuccess{})
}

func TestQRChannel_NonTerminalEventsAfterClose(t *testing.T) {
	qrc, ch := newTestQRChannel(t, context.Background())
	qrc.handleEvent(&events.PairSuccess{})
	qrc.handleEvent(&events.PairPasskeyError{Error: errors.New("test")})
	qrc.handleEvent(&events.QRScannedWithoutMultidevice{})
	qrc.handleEvent(&events.PairPasskeyRequest{})
	qrc.handleEvent(&events.PairPasskeyConfirmation{})
	// Also call the senders directly, bypassing the fast path in handleEvent.
	qrc.sendOrWarn(QRChannelScannedWithoutMultidevice)
	items := drain(t, ch)
	if len(items) != 1 || items[0].Event != QRChannelSuccess.Event {
		t.Fatalf("expected only success item, got %+v", items)
	}
}

func TestQRChannel_NonTerminalEventsBeforeClose(t *testing.T) {
	qrc, ch := newTestQRChannel(t, context.Background())
	qrc.handleEvent(&events.PairPasskeyError{Error: errors.New("test")})
	qrc.handleEvent(&events.QRScannedWithoutMultidevice{})
	qrc.handleEvent(&events.PairSuccess{})
	items := drain(t, ch)
	if len(items) != 3 || items[0].Event != QRChannelEventError || items[1].Event != QRChannelScannedWithoutMultidevice.Event || items[2].Event != QRChannelSuccess.Event {
		t.Fatalf("unexpected items %+v", items)
	}
}

func TestQRChannel_FinishWithFullBuffer(t *testing.T) {
	qrc, ch := newTestQRChannel(t, context.Background())
	for range cap(ch) {
		ch <- QRChannelItem{Event: QRChannelEventCode}
	}
	done := make(chan bool)
	go func() { done <- qrc.finish(&QRChannelSuccess) }()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("expected finish to return true")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("finish blocked with a full output buffer")
	}
	items := drain(t, ch)
	if len(items) != cap(ch) {
		t.Fatalf("expected %d buffered items, got %d", cap(ch), len(items))
	}
	for _, item := range items {
		if item.Event != QRChannelEventCode {
			t.Fatalf("expected the final item to be dropped, got %+v", items)
		}
	}
}
