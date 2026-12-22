// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"strings"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
)

func TestRefreshMediaConnPreservesCacheOnError(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	cached := &MediaConn{
		Auth:      "valid-auth",
		TTL:       300,
		FetchedAt: time.Now(),
		Hosts:     []MediaConnHost{{Hostname: "mmg.whatsapp.net"}},
	}
	cli.mediaConnCache = cached

	// Disconnected client causes queryMediaConn to fail during a forced refresh.
	if _, err := cli.refreshMediaConn(context.Background(), true); err == nil {
		t.Fatal("expected forced refresh on disconnected client to fail")
	}

	got, err := cli.refreshMediaConn(context.Background(), false)
	if err != nil {
		t.Fatalf("expected still-valid cache to survive failed forced refresh, got error: %v", err)
	}
	if got != cached {
		t.Fatalf("refreshMediaConn() = %p, want original cached pointer %p", got, cached)
	}
}

func TestParseMediaConnHostErrorIncludesChildErrors(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	resp := &waBinary.Node{
		Tag: "iq",
		Content: []waBinary.Node{{
			Tag: "media_conn",
			Attrs: waBinary.Attrs{
				"auth":        "tok",
				"ttl":         "60",
				"auth_ttl":    "60",
				"max_buckets": "4",
			},
			Content: []waBinary.Node{{
				Tag:   "host",
				Attrs: waBinary.Attrs{},
			}},
		}},
	}
	_, err := cli.parseMediaConn(resp)
	if err == nil {
		t.Fatal("expected error for <host> missing hostname")
	}
	if !strings.Contains(err.Error(), "hostname") {
		t.Fatalf("error %q does not include child attribute error for 'hostname'", err.Error())
	}
}

func TestParseMediaConnRejectsEmptyHosts(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	resp := &waBinary.Node{
		Tag: "iq",
		Content: []waBinary.Node{{
			Tag: "media_conn",
			Attrs: waBinary.Attrs{
				"auth":        "tok",
				"ttl":         "60",
				"auth_ttl":    "60",
				"max_buckets": "4",
			},
		}},
	}
	mc, err := cli.parseMediaConn(resp)
	if err == nil {
		t.Fatalf("expected error for <media_conn> with no hosts, got %+v", mc)
	}
}

func TestParseMediaConnValidResponse(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	resp := &waBinary.Node{
		Tag: "iq",
		Content: []waBinary.Node{{
			Tag: "media_conn",
			Attrs: waBinary.Attrs{
				"auth":        "tok",
				"ttl":         "60",
				"auth_ttl":    "120",
				"max_buckets": "4",
			},
			Content: []waBinary.Node{{
				Tag:   "host",
				Attrs: waBinary.Attrs{"hostname": "mmg.whatsapp.net"},
			}},
		}},
	}
	mc, err := cli.parseMediaConn(resp)
	if err != nil {
		t.Fatalf("parseMediaConn() error = %v", err)
	}
	if mc.Auth != "tok" || mc.TTL != 60 || mc.AuthTTL != 120 || mc.MaxBuckets != 4 {
		t.Fatalf("unexpected MediaConn fields: %+v", mc)
	}
	if len(mc.Hosts) != 1 || mc.Hosts[0].Hostname != "mmg.whatsapp.net" {
		t.Fatalf("unexpected MediaConn hosts: %+v", mc.Hosts)
	}
}
