// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"strconv"
	"sync"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
)

func newTestClientForWaiters() *Client {
	return &Client{
		responseWaiters: make(map[string]chan<- *waBinary.Node),
	}
}

func TestCancelResponseAfterReceive(t *testing.T) {
	cli := newTestClientForWaiters()
	ch := cli.waitResponse("req-1")
	node := &waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"id": "req-1", "type": "result"}}

	if !cli.receiveResponse(context.Background(), node) {
		t.Fatal("expected receiveResponse to match waiter")
	}
	// Canceling after the response was already delivered must not panic or close ch.
	cli.cancelResponse("req-1", ch)

	got, ok := <-ch
	if !ok || got != node {
		t.Fatalf("expected delivered node %v, got %v (ok=%v)", node, got, ok)
	}
}

func TestCancelResponseAfterClear(t *testing.T) {
	cli := newTestClientForWaiters()
	ch := cli.waitResponse("req-2")

	cli.clearResponseWaiters(xmlStreamEndNode)
	cli.cancelResponse("req-2", ch)

	got, ok := <-ch
	if !ok || got != xmlStreamEndNode {
		t.Fatalf("expected xmlStreamEndNode, got %v (ok=%v)", got, ok)
	}

	// Also verify cancelResponse does not double-close if clearResponseWaiters closed a full channel.
	fullCh := cli.waitResponse("req-2-full")
	fullCh <- &waBinary.Node{Tag: "ack"}
	cli.clearResponseWaiters(xmlStreamEndNode)
	cli.cancelResponse("req-2-full", fullCh)
}

func TestCancelResponseTwice(t *testing.T) {
	cli := newTestClientForWaiters()
	ch := cli.waitResponse("req-3")

	cli.cancelResponse("req-3", ch)
	cli.cancelResponse("req-3", ch)

	if _, ok := <-ch; ok {
		t.Fatal("expected channel to be closed")
	}
}

func TestCancelResponseDoesNotRemoveReplacement(t *testing.T) {
	cli := newTestClientForWaiters()
	ch1 := cli.waitResponse("req-4")
	ch2 := cli.waitResponse("req-4")

	cli.cancelResponse("req-4", ch1)

	node := &waBinary.Node{Tag: "ack", Attrs: waBinary.Attrs{"id": "req-4"}}
	if !cli.receiveResponse(context.Background(), node) {
		t.Fatal("expected replacement waiter to remain registered")
	}
	got := <-ch2
	if got != node {
		t.Fatalf("expected %v, got %v", node, got)
	}
}

func TestReceiveCancelClearResponseRace(t *testing.T) {
	cli := newTestClientForWaiters()
	ctx := context.Background()

	for i := 0; i < 500; i++ {
		id := "race-" + strconv.Itoa(i)
		ch := cli.waitResponse(id)
		node := &waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"id": id, "type": "result"}}

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			cli.receiveResponse(ctx, node)
		}()
		go func() {
			defer wg.Done()
			cli.cancelResponse(id, ch)
		}()
		go func() {
			defer wg.Done()
			if i%5 == 0 {
				cli.clearResponseWaiters(xmlStreamEndNode)
			}
		}()
		wg.Wait()
	}
}
