// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func newTestConnectionClient() *Client {
	dev := *store.NoopDevice
	jid := types.NewJID("1234567890", types.DefaultUserServer)
	dev.ID = &jid
	dev.LID = types.NewJID("1234567890", types.HiddenUserServer)
	noop := &store.NoopStore{}
	dev.SetAllStores(noop)
	dev.Container = noop
	return NewClient(&dev, nil)
}

func TestHandleConnectFailureCATWithoutRefreshHandler(t *testing.T) {
	for _, reason := range []events.ConnectFailureReason{
		events.ConnectFailureCATInvalid,
		events.ConnectFailureCATExpired,
	} {
		t.Run(reason.NumberString(), func(t *testing.T) {
			cli := newTestConnectionClient()
			evtCh := make(chan any, 1)
			cli.AddEventHandler(func(evt any) {
				evtCh <- evt
			})

			node := &waBinary.Node{
				Tag: "failure",
				Attrs: waBinary.Attrs{
					"reason":  reason.NumberString(),
					"message": "cat failed",
				},
			}
			cli.handleConnectFailure(context.Background(), node)

			if !cli.isExpectedDisconnect() {
				t.Fatalf("expected disconnect to be marked expected when RefreshCAT is nil for reason %s", reason.NumberString())
			}

			select {
			case raw := <-evtCh:
				cf, ok := raw.(*events.ConnectFailure)
				if !ok {
					t.Fatalf("expected *events.ConnectFailure, got %T", raw)
				}
				if cf.Reason != reason {
					t.Fatalf("expected reason %v, got %v", reason, cf.Reason)
				}
				if cf.Message != "cat failed" {
					t.Fatalf("expected message %q, got %q", "cat failed", cf.Message)
				}
			case <-time.After(time.Second):
				t.Fatalf("timed out waiting for *events.ConnectFailure for reason %s", reason.NumberString())
			}
		})
	}
}

func TestHandleConnectFailureCATWithRefreshHandler(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		cli := newTestConnectionClient()
		refreshed := false
		cli.RefreshCAT = func(ctx context.Context) error {
			refreshed = true
			return nil
		}
		evtCh := make(chan any, 1)
		cli.AddEventHandler(func(evt any) {
			evtCh <- evt
		})

		node := &waBinary.Node{
			Tag:   "failure",
			Attrs: waBinary.Attrs{"reason": events.ConnectFailureCATExpired.NumberString()},
		}
		cli.handleConnectFailure(context.Background(), node)

		if !refreshed {
			t.Fatal("expected RefreshCAT to be called")
		}
		if cli.isExpectedDisconnect() {
			t.Fatal("did not expect disconnect to be marked expected when RefreshCAT succeeds")
		}
		select {
		case evt := <-evtCh:
			t.Fatalf("did not expect any event when RefreshCAT succeeds, got %T", evt)
		case <-time.After(50 * time.Millisecond):
		}
	})

	t.Run("error", func(t *testing.T) {
		cli := newTestConnectionClient()
		refreshErr := errors.New("cat refresh boom")
		cli.RefreshCAT = func(ctx context.Context) error {
			return refreshErr
		}
		evtCh := make(chan any, 1)
		cli.AddEventHandler(func(evt any) {
			evtCh <- evt
		})

		node := &waBinary.Node{
			Tag:   "failure",
			Attrs: waBinary.Attrs{"reason": events.ConnectFailureCATInvalid.NumberString()},
		}
		cli.handleConnectFailure(context.Background(), node)

		if !cli.isExpectedDisconnect() {
			t.Fatal("expected disconnect to be marked expected when RefreshCAT fails")
		}
		select {
		case raw := <-evtCh:
			catErr, ok := raw.(*events.CATRefreshError)
			if !ok {
				t.Fatalf("expected *events.CATRefreshError, got %T", raw)
			}
			if !errors.Is(catErr.Error, refreshErr) {
				t.Fatalf("expected error %v, got %v", refreshErr, catErr.Error)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for *events.CATRefreshError")
		}
	})
}

func TestHandleConnectSuccessServerTimeOffset(t *testing.T) {
	t.Run("missing or invalid t does not corrupt serverTimeOffset", func(t *testing.T) {
		for name, attrs := range map[string]waBinary.Attrs{
			"missing": {},
			"zero":    {"t": "0"},
			"invalid": {"t": "not-a-timestamp"},
		} {
			t.Run(name, func(t *testing.T) {
				cli := newTestConnectionClient()
				const initialOffset = int64(5 * time.Second)
				cli.serverTimeOffset.Store(initialOffset)

				connectedCh := make(chan struct{}, 1)
				cli.AddEventHandler(func(evt any) {
					if _, ok := evt.(*events.Connected); ok {
						connectedCh <- struct{}{}
					}
				})

				cli.handleConnectSuccess(context.Background(), &waBinary.Node{
					Tag:   "success",
					Attrs: attrs,
				})

				select {
				case <-connectedCh:
				case <-time.After(time.Second):
					t.Fatal("timed out waiting for *events.Connected")
				}

				if got := cli.serverTimeOffset.Load(); got != initialOffset {
					t.Fatalf("expected serverTimeOffset to remain %d, got %d", initialOffset, got)
				}
				unifiedID, err := strconv.ParseInt(cli.getUnifiedSessionID(), 10, 64)
				if err != nil {
					t.Fatalf("failed to parse unified session ID: %v", err)
				}
				if unifiedID < 0 {
					t.Fatalf("expected non-negative unified session ID, got %d", unifiedID)
				}
			})
		}
	})

	t.Run("valid t updates serverTimeOffset", func(t *testing.T) {
		cli := newTestConnectionClient()
		connectedCh := make(chan struct{}, 1)
		cli.AddEventHandler(func(evt any) {
			if _, ok := evt.(*events.Connected); ok {
				connectedCh <- struct{}{}
			}
		})

		serverTime := time.Now().Round(time.Second).Add(10 * time.Second)
		cli.handleConnectSuccess(context.Background(), &waBinary.Node{
			Tag: "success",
			Attrs: waBinary.Attrs{
				"t": strconv.FormatInt(serverTime.Unix(), 10),
			},
		})

		select {
		case <-connectedCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for *events.Connected")
		}

		got := time.Duration(cli.serverTimeOffset.Load())
		if got < 8*time.Second || got > 12*time.Second {
			t.Fatalf("expected serverTimeOffset around 10s, got %v", got)
		}
	})
}
