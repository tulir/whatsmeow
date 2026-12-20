// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func newTestKeepAliveClient(t *testing.T) (*Client, <-chan struct{}, context.Context) {
	t.Helper()

	frameReceived := make(chan struct{}, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, _, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			select {
			case frameReceived <- struct{}{}:
			default:
			}
		}
	}))
	t.Cleanup(srv.Close)

	connCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	fs := socket.NewFrameSocket(waLog.Noop, srv.Client())
	fs.URL = "ws" + strings.TrimPrefix(srv.URL, "http")
	if err := fs.Connect(connCtx); err != nil {
		t.Fatalf("failed to connect test frame socket: %v", err)
	}

	nh := socket.NewNoiseHandshake()
	nh.Start(socket.NoiseStartPattern, socket.WAConnHeader)
	ns, err := nh.Finish(fs, func(context.Context, []byte) {}, func(context.Context, *socket.NoiseSocket, bool) {})
	if err != nil {
		t.Fatalf("failed to create test noise socket: %v", err)
	}
	t.Cleanup(func() {
		ns.Stop(true, false)
	})

	cli := NewClient(&store.Device{}, waLog.Noop)
	cli.socket = ns
	return cli, frameReceived, fs.Context()
}

func saveKeepAliveGlobals(t *testing.T) {
	t.Helper()
	origMin := KeepAliveIntervalMin
	origMax := KeepAliveIntervalMax
	origDeadline := KeepAliveResponseDeadline
	t.Cleanup(func() {
		KeepAliveIntervalMin = origMin
		KeepAliveIntervalMax = origMax
		KeepAliveResponseDeadline = origDeadline
	})
}

func TestSendKeepAliveResponses(t *testing.T) {
	saveKeepAliveGlobals(t)
	KeepAliveResponseDeadline = 200 * time.Millisecond

	tests := []struct {
		name         string
		respond      func(cli *Client, reqID string)
		wantSuccess  bool
		wantContinue bool
	}{
		{
			name: "normal IQ result",
			respond: func(cli *Client, reqID string) {
				cli.receiveResponse(context.Background(), &waBinary.Node{
					Tag:   "iq",
					Attrs: waBinary.Attrs{"id": reqID, "type": "result"},
				})
			},
			wantSuccess:  true,
			wantContinue: true,
		},
		{
			name: "xmlstreamend disconnect",
			respond: func(cli *Client, _ string) {
				cli.clearResponseWaiters(xmlStreamEndNode)
			},
			wantSuccess:  false,
			wantContinue: false,
		},
		{
			name: "stream error disconnect",
			respond: func(cli *Client, _ string) {
				cli.clearResponseWaiters(&waBinary.Node{
					Tag:   "stream:error",
					Attrs: waBinary.Attrs{"code": "515"},
				})
			},
			wantSuccess:  false,
			wantContinue: false,
		},
		{
			name: "closed waiter channel",
			respond: func(cli *Client, reqID string) {
				cli.responseWaitersLock.Lock()
				if waiter, ok := cli.responseWaiters[reqID]; ok {
					close(waiter)
					delete(cli.responseWaiters, reqID)
				}
				cli.responseWaitersLock.Unlock()
			},
			wantSuccess:  false,
			wantContinue: false,
		},
		{
			name:         "timeout",
			respond:      func(*Client, string) {},
			wantSuccess:  false,
			wantContinue: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cli, frameReceived, connCtx := newTestKeepAliveClient(t)

			type result struct {
				isSuccess      bool
				shouldContinue bool
			}
			resCh := make(chan result, 1)
			go func() {
				ok, cont := cli.sendKeepAlive(connCtx)
				resCh <- result{ok, cont}
			}()

			select {
			case <-frameReceived:
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for keepalive frame")
			}

			reqID := *cli.lastKeepAliveID.Load()
			tc.respond(cli, reqID)

			select {
			case res := <-resCh:
				if res.isSuccess != tc.wantSuccess || res.shouldContinue != tc.wantContinue {
					t.Fatalf("sendKeepAlive() = (%v, %v), want (%v, %v)",
						res.isSuccess, res.shouldContinue, tc.wantSuccess, tc.wantContinue)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for sendKeepAlive to return")
			}
		})
	}
}

func TestKeepAliveLoopEqualAndInvertedIntervals(t *testing.T) {
	saveKeepAliveGlobals(t)
	KeepAliveResponseDeadline = 50 * time.Millisecond

	for _, tc := range []struct {
		name string
		min  time.Duration
		max  time.Duration
	}{
		{name: "equal", min: 5 * time.Millisecond, max: 5 * time.Millisecond},
		{name: "inverted", min: 10 * time.Millisecond, max: 5 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			KeepAliveIntervalMin = tc.min
			KeepAliveIntervalMax = tc.max

			cli, frameReceived, baseConnCtx := newTestKeepAliveClient(t)
			connCtx, cancel := context.WithCancel(baseConnCtx)
			defer cancel()

			done := make(chan struct{})
			go func() {
				defer close(done)
				cli.keepAliveLoop(context.Background(), connCtx)
			}()

			select {
			case <-frameReceived:
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for keepalive frame")
			}

			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("keepAliveLoop did not exit after context cancellation")
			}
		})
	}
}

func TestKeepAliveLoopNoSpuriousRestoredOnStreamError(t *testing.T) {
	saveKeepAliveGlobals(t)
	KeepAliveIntervalMin = 5 * time.Millisecond
	KeepAliveIntervalMax = 5 * time.Millisecond
	KeepAliveResponseDeadline = 30 * time.Millisecond

	cli, frameReceived, connCtx := newTestKeepAliveClient(t)
	timeoutEvt := make(chan *events.KeepAliveTimeout, 4)
	restoredEvt := make(chan *events.KeepAliveRestored, 4)
	cli.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.KeepAliveTimeout:
			timeoutEvt <- e
		case *events.KeepAliveRestored:
			restoredEvt <- e
		}
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		cli.keepAliveLoop(context.Background(), connCtx)
	}()

	// First keepalive frame: let it time out so errorCount becomes 1.
	select {
	case <-frameReceived:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first keepalive frame")
	}
	select {
	case <-timeoutEvt:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for KeepAliveTimeout event")
	}

	// Second keepalive frame: simulate a stream:error arriving before socket close.
	select {
	case <-frameReceived:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for second keepalive frame")
	}
	cli.clearResponseWaiters(&waBinary.Node{
		Tag:   "stream:error",
		Attrs: waBinary.Attrs{"code": "515"},
	})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("keepAliveLoop did not exit after stream:error")
	}

	// Give any async dispatchEvent goroutines a moment to run.
	time.Sleep(20 * time.Millisecond)
	select {
	case <-restoredEvt:
		t.Fatal("received spurious KeepAliveRestored event on stream:error")
	default:
	}
}
