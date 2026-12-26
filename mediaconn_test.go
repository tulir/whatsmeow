// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"strings"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestParseMediaConn(t *testing.T) {
	cli := &Client{Log: waLog.Noop}

	t.Run("valid response", func(t *testing.T) {
		resp := &waBinary.Node{
			Tag: "iq",
			Content: []waBinary.Node{{
				Tag: "media_conn",
				Attrs: waBinary.Attrs{
					"auth":        "test-auth",
					"ttl":         "3600",
					"auth_ttl":    "7200",
					"max_buckets": "4",
				},
				Content: []waBinary.Node{
					{Tag: "host", Attrs: waBinary.Attrs{"hostname": "mmg.whatsapp.net"}},
					{Tag: "host", Attrs: waBinary.Attrs{"hostname": "media.whatsapp.net"}},
				},
			}},
		}
		mc, err := cli.parseMediaConn(resp)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if mc.Auth != "test-auth" || mc.TTL != 3600 || mc.AuthTTL != 7200 || mc.MaxBuckets != 4 {
			t.Fatalf("unexpected media conn metadata: %+v", mc)
		}
		if len(mc.Hosts) != 2 || mc.Hosts[0].Hostname != "mmg.whatsapp.net" || mc.Hosts[1].Hostname != "media.whatsapp.net" {
			t.Fatalf("unexpected hosts: %+v", mc.Hosts)
		}
	})

	t.Run("no hosts returned", func(t *testing.T) {
		resp := &waBinary.Node{
			Tag: "iq",
			Content: []waBinary.Node{{
				Tag: "media_conn",
				Attrs: waBinary.Attrs{
					"auth":        "test-auth",
					"ttl":         "3600",
					"auth_ttl":    "7200",
					"max_buckets": "4",
				},
			}},
		}
		mc, err := cli.parseMediaConn(resp)
		if err == nil {
			t.Fatalf("expected error for empty hosts, got %+v", mc)
		}
	})

	t.Run("only unexpected children", func(t *testing.T) {
		resp := &waBinary.Node{
			Tag: "iq",
			Content: []waBinary.Node{{
				Tag: "media_conn",
				Attrs: waBinary.Attrs{
					"auth":        "test-auth",
					"ttl":         "3600",
					"auth_ttl":    "7200",
					"max_buckets": "4",
				},
				Content: []waBinary.Node{
					{Tag: "other"},
				},
			}},
		}
		mc, err := cli.parseMediaConn(resp)
		if err == nil {
			t.Fatalf("expected error when no host children exist, got %+v", mc)
		}
	})

	t.Run("missing hostname reports child attr errors", func(t *testing.T) {
		resp := &waBinary.Node{
			Tag: "iq",
			Content: []waBinary.Node{{
				Tag: "media_conn",
				Attrs: waBinary.Attrs{
					"auth":        "test-auth",
					"ttl":         "3600",
					"auth_ttl":    "7200",
					"max_buckets": "4",
				},
				Content: []waBinary.Node{
					{Tag: "host", Attrs: waBinary.Attrs{}},
				},
			}},
		}
		_, err := cli.parseMediaConn(resp)
		if err == nil {
			t.Fatalf("expected error for missing hostname")
		}
		if !strings.Contains(err.Error(), "hostname") {
			t.Fatalf("expected error to mention missing hostname attribute, got: %v", err)
		}
	})

	t.Run("empty hostname rejected", func(t *testing.T) {
		resp := &waBinary.Node{
			Tag: "iq",
			Content: []waBinary.Node{{
				Tag: "media_conn",
				Attrs: waBinary.Attrs{
					"auth":        "test-auth",
					"ttl":         "3600",
					"auth_ttl":    "7200",
					"max_buckets": "4",
				},
				Content: []waBinary.Node{
					{Tag: "host", Attrs: waBinary.Attrs{"hostname": ""}},
				},
			}},
		}
		mc, err := cli.parseMediaConn(resp)
		if err == nil {
			t.Fatalf("expected error for empty hostname, got %+v", mc)
		}
	})
}
