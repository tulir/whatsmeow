// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestConvertQueryID(t *testing.T) {
	origPayload := store.BaseClientPayload
	t.Cleanup(func() {
		store.BaseClientPayload = origPayload
	})

	jid := types.NewJID("1234567890", types.DefaultUserServer)
	cli := &Client{
		Store: &store.Device{
			ID: &jid,
		},
	}

	t.Run("macOS platform with WebInfo converts to desktop query ID", func(t *testing.T) {
		payload := proto.Clone(origPayload).(*waWa6.ClientPayload)
		payload.UserAgent.Platform = waWa6.ClientPayload_UserAgent_MACOS.Enum()
		payload.WebInfo = &waWa6.ClientPayload_WebInfo{
			WebSubPlatform: waWa6.ClientPayload_WebInfo_WEB_BROWSER.Enum(),
		}
		store.BaseClientPayload = payload

		if got := convertQueryID(cli, queryFetchNewsletter); got != queryFetchNewsletterDesktop {
			t.Fatalf("got %q, want %q", got, queryFetchNewsletterDesktop)
		}
		if got := convertQueryID(cli, mutationCreateNewsletter); got != mutationCreateNewsletterDesktop {
			t.Fatalf("got %q, want %q", got, mutationCreateNewsletterDesktop)
		}
		if got := convertQueryID(cli, "unknown-query-id"); got != "unknown-query-id" {
			t.Fatalf("got %q, want %q", got, "unknown-query-id")
		}
	})

	t.Run("web platform with WebInfo keeps web query ID", func(t *testing.T) {
		payload := proto.Clone(origPayload).(*waWa6.ClientPayload)
		payload.UserAgent.Platform = waWa6.ClientPayload_UserAgent_WEB.Enum()
		payload.WebInfo = &waWa6.ClientPayload_WebInfo{
			WebSubPlatform: waWa6.ClientPayload_WebInfo_WEB_BROWSER.Enum(),
		}
		store.BaseClientPayload = payload

		if got := convertQueryID(cli, queryFetchNewsletter); got != queryFetchNewsletter {
			t.Fatalf("got %q, want %q", got, queryFetchNewsletter)
		}
	})

	t.Run("nil WebInfo converts to desktop query ID", func(t *testing.T) {
		payload := proto.Clone(origPayload).(*waWa6.ClientPayload)
		payload.UserAgent.Platform = waWa6.ClientPayload_UserAgent_WEB.Enum()
		payload.WebInfo = nil
		store.BaseClientPayload = payload

		if got := convertQueryID(cli, queryFetchNewsletter); got != queryFetchNewsletterDesktop {
			t.Fatalf("got %q, want %q", got, queryFetchNewsletterDesktop)
		}
	})

	t.Run("nil UserAgent does not panic", func(t *testing.T) {
		payload := proto.Clone(origPayload).(*waWa6.ClientPayload)
		payload.UserAgent = nil
		payload.WebInfo = &waWa6.ClientPayload_WebInfo{
			WebSubPlatform: waWa6.ClientPayload_WebInfo_WEB_BROWSER.Enum(),
		}
		store.BaseClientPayload = payload

		if got := convertQueryID(cli, queryFetchNewsletter); got != queryFetchNewsletter {
			t.Fatalf("got %q, want %q", got, queryFetchNewsletter)
		}
	})
}
