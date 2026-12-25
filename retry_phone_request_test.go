// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// phoneRequestLog records log lines about requests for unavailable messages sent to the phone.
// Without a logged-in store, every such request fails and is logged as a warning.
type phoneRequestLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *phoneRequestLog) add(msg string, args ...any) {
	line := fmt.Sprintf(msg, args...)
	if !strings.Contains(line, "request for unavailable message") && !strings.Contains(line, "Requested message") {
		return
	}
	l.mu.Lock()
	l.lines = append(l.lines, line)
	l.mu.Unlock()
}

func (l *phoneRequestLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lines)
}

func (l *phoneRequestLog) Warnf(msg string, args ...any)  { l.add(msg, args...) }
func (l *phoneRequestLog) Errorf(msg string, args ...any) { l.add(msg, args...) }
func (l *phoneRequestLog) Infof(msg string, args ...any)  { l.add(msg, args...) }
func (l *phoneRequestLog) Debugf(msg string, args ...any) { l.add(msg, args...) }
func (l *phoneRequestLog) Sub(string) waLog.Logger        { return l }

func newPhoneRequestTestClient(log waLog.Logger) *Client {
	cli := NewClient(&store.Device{}, log)
	cli.AutomaticMessageRerequestFromPhone = true
	return cli
}

func (cli *Client) hasPendingPhoneRequest(id types.MessageID) bool {
	cli.pendingPhoneRerequestsLock.RLock()
	defer cli.pendingPhoneRerequestsLock.RUnlock()
	_, ok := cli.pendingPhoneRerequests[id]
	return ok
}

func waitForPendingPhoneRequest(t *testing.T, cli *Client, id types.MessageID) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cli.hasPendingPhoneRequest(id) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected a delayed phone request to be scheduled for %s", id)
}

func setPhoneRequestDelay(t *testing.T, delay time.Duration) {
	t.Helper()
	orig := RequestFromPhoneDelay
	RequestFromPhoneDelay = delay
	t.Cleanup(func() { RequestFromPhoneDelay = orig })
}

func retryReceiptNode(id types.MessageID) *waBinary.Node {
	return &waBinary.Node{
		Tag:   "message",
		Attrs: waBinary.Attrs{"id": id, "from": types.NewJID("1234567890", types.DefaultUserServer)},
	}
}

func TestSendRetryReceiptDelaysPhoneRequest(t *testing.T) {
	for _, syncAck := range []bool{false, true} {
		t.Run(fmt.Sprintf("SynchronousAck=%t", syncAck), func(t *testing.T) {
			setPhoneRequestDelay(t, time.Hour)
			log := &phoneRequestLog{}
			cli := newPhoneRequestTestClient(log)
			cli.SynchronousAck = syncAck
			id := types.MessageID("DELAYED1")
			info := &types.MessageInfo{ID: id}

			cli.sendRetryReceipt(context.Background(), retryReceiptNode(id), info, false)

			waitForPendingPhoneRequest(t, cli, id)
			if n := log.count(); n != 0 {
				t.Fatalf("phone request was sent immediately instead of being delayed: %d log lines", n)
			}
			cli.cancelDelayedRequestFromPhone(id)
		})
	}
}

func TestSendRetryReceiptPhoneRequestSentAfterDelay(t *testing.T) {
	setPhoneRequestDelay(t, 20*time.Millisecond)
	log := &phoneRequestLog{}
	cli := newPhoneRequestTestClient(log)
	cli.SynchronousAck = true
	id := types.MessageID("DELAYED2")

	cli.sendRetryReceipt(context.Background(), retryReceiptNode(id), &types.MessageInfo{ID: id}, false)

	deadline := time.Now().Add(2 * time.Second)
	for log.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if log.count() != 1 {
		t.Fatalf("expected exactly one phone request after the delay, got %d", log.count())
	}
}

func TestSendRetryReceiptCancelledPhoneRequestNotSent(t *testing.T) {
	setPhoneRequestDelay(t, 50*time.Millisecond)
	log := &phoneRequestLog{}
	cli := newPhoneRequestTestClient(log)
	cli.SynchronousAck = true
	id := types.MessageID("CANCELLED1")

	cli.sendRetryReceipt(context.Background(), retryReceiptNode(id), &types.MessageInfo{ID: id}, false)
	waitForPendingPhoneRequest(t, cli, id)
	cli.cancelDelayedRequestFromPhone(id)

	time.Sleep(200 * time.Millisecond)
	if n := log.count(); n != 0 {
		t.Fatalf("cancelled phone request was still sent: %d log lines", n)
	}
}

func TestSendRetryReceiptPhoneRequestDisabled(t *testing.T) {
	for _, syncAck := range []bool{false, true} {
		t.Run(fmt.Sprintf("SynchronousAck=%t", syncAck), func(t *testing.T) {
			setPhoneRequestDelay(t, 20*time.Millisecond)
			log := &phoneRequestLog{}
			cli := newPhoneRequestTestClient(log)
			cli.AutomaticMessageRerequestFromPhone = false
			cli.SynchronousAck = syncAck
			id := types.MessageID("DISABLED1")

			cli.sendRetryReceipt(context.Background(), retryReceiptNode(id), &types.MessageInfo{ID: id}, false)

			time.Sleep(150 * time.Millisecond)
			if cli.hasPendingPhoneRequest(id) {
				t.Fatalf("phone request was scheduled even though automatic rerequests are disabled")
			}
			if n := log.count(); n != 0 {
				t.Fatalf("phone request was sent even though automatic rerequests are disabled: %d log lines", n)
			}
		})
	}
}
