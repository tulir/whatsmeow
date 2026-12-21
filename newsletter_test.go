// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func newTestClientForNewsletterWait() *Client {
	return &Client{
		responseWaiters: make(map[string]chan<- *waBinary.Node),
	}
}

func TestNewsletterMarkViewedNilClientAndNotConnected(t *testing.T) {
	var nilCli *Client
	jid := types.NewJID("120363000000", types.NewsletterServer)
	if err := nilCli.NewsletterMarkViewed(context.Background(), jid, []types.MessageServerID{1}); !errors.Is(err, ErrClientIsNil) {
		t.Fatalf("nil client error = %v, want %v", err, ErrClientIsNil)
	}

	cli := newTestClientForNewsletterWait()
	if err := cli.NewsletterMarkViewed(context.Background(), jid, []types.MessageServerID{1}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("disconnected client error = %v, want %v", err, ErrNotConnected)
	}
	cli.responseWaitersLock.Lock()
	remaining := len(cli.responseWaiters)
	cli.responseWaitersLock.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 remaining responseWaiters after send error, got %d", remaining)
	}
}

func TestWaitNewsletterMarkViewedAckSuccess(t *testing.T) {
	cli := newTestClientForNewsletterWait()
	reqID := "nl-ack-1"
	resp := cli.waitResponse(reqID)

	go func() {
		cli.receiveResponse(context.Background(), &waBinary.Node{
			Tag:   "ack",
			Attrs: waBinary.Attrs{"id": reqID, "class": "receipt", "type": "view"},
		})
	}()

	if err := cli.waitNewsletterMarkViewed(context.Background(), reqID, resp, time.Second); err != nil {
		t.Fatalf("waitNewsletterMarkViewed() = %v, want nil", err)
	}
}

func TestWaitNewsletterMarkViewedContextCanceled(t *testing.T) {
	cli := newTestClientForNewsletterWait()
	reqID := "nl-cancel-1"
	resp := cli.waitResponse(reqID)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := cli.waitNewsletterMarkViewed(ctx, reqID, resp, time.Minute)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("waitNewsletterMarkViewed() = %v, want %v", err, context.Canceled)
	}

	cli.responseWaitersLock.Lock()
	_, stillRegistered := cli.responseWaiters[reqID]
	cli.responseWaitersLock.Unlock()
	if stillRegistered {
		t.Fatal("response waiter was not cleaned up on context cancellation")
	}
}

func TestWaitNewsletterMarkViewedTimeout(t *testing.T) {
	cli := newTestClientForNewsletterWait()
	reqID := "nl-timeout-1"
	resp := cli.waitResponse(reqID)

	err := cli.waitNewsletterMarkViewed(context.Background(), reqID, resp, 20*time.Millisecond)
	if !errors.Is(err, ErrIQTimedOut) {
		t.Fatalf("waitNewsletterMarkViewed() = %v, want %v", err, ErrIQTimedOut)
	}

	cli.responseWaitersLock.Lock()
	_, stillRegistered := cli.responseWaiters[reqID]
	cli.responseWaitersLock.Unlock()
	if stillRegistered {
		t.Fatal("response waiter was not cleaned up on timeout")
	}
}

func TestWaitNewsletterMarkViewedDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name string
		send func(cli *Client, resp chan *waBinary.Node)
	}{
		{
			name: "xmlstreamend",
			send: func(cli *Client, _ chan *waBinary.Node) {
				cli.clearResponseWaiters(xmlStreamEndNode)
			},
		},
		{
			name: "stream-error",
			send: func(cli *Client, _ chan *waBinary.Node) {
				cli.clearResponseWaiters(&waBinary.Node{Tag: "stream:error"})
			},
		},
		{
			name: "closed-channel",
			send: func(_ *Client, resp chan *waBinary.Node) {
				close(resp)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newTestClientForNewsletterWait()
			reqID := "nl-disc-" + tc.name
			resp := cli.waitResponse(reqID)
			tc.send(cli, resp)

			err := cli.waitNewsletterMarkViewed(context.Background(), reqID, resp, time.Second)
			var discErr *DisconnectedError
			if !errors.As(err, &discErr) {
				t.Fatalf("waitNewsletterMarkViewed() = %v, want *DisconnectedError", err)
			}
		})
	}
}
