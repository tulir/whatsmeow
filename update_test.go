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
	"net/url"
	"testing"
)

// redirectTransport sends every request to the test server instead of web.whatsapp.com.
type redirectTransport struct {
	target *url.URL
}

func (rt redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.URL.Scheme = rt.target.Scheme
	r2.URL.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(r2)
}

func TestGetLatestVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><script>{"client_revision":1060380832,"other":1}</script></html>`))
	}))
	defer srv.Close()
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Transport = redirectTransport{target}

	for _, tc := range []struct {
		name string
		ctx  context.Context
	}{
		{"background context", context.Background()},
		// The example in the GetLatestVersion godoc passes a nil context.
		{"nil context", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ver, err := GetLatestVersion(tc.ctx, client)
			if err != nil {
				t.Fatalf("GetLatestVersion returned error: %v", err)
			}
			if ver[0] != 2 || ver[1] != 3000 || ver[2] != 1060380832 {
				t.Fatalf("unexpected version %v", ver)
			}
		})
	}
}
