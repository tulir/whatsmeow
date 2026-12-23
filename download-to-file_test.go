// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/util/cbcutil"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type resultBody struct {
	data []byte
	err  error
}

func (rb *resultBody) Read(p []byte) (int, error) {
	if len(rb.data) == 0 {
		return 0, rb.err
	}
	n := copy(p, rb.data)
	rb.data = rb.data[n:]
	return n, nil
}

func (rb *resultBody) Close() error { return nil }

type fakeResponse struct {
	status     int
	retryAfter string
	body       []byte
	bodyErr    error // returned after body is read, io.EOF if nil
}

func okResponse(body []byte) fakeResponse { return fakeResponse{status: 200, body: body} }

func unavailable(retryAfter string) fakeResponse {
	return fakeResponse{status: http.StatusServiceUnavailable, retryAfter: retryAfter}
}

// fakeTransport serves queued responses per host and records the number of requests.
type fakeTransport struct {
	lock  sync.Mutex
	hosts map[string][]fakeResponse
	calls map[string]int
}

func newFakeTransport(hosts map[string][]fakeResponse) *fakeTransport {
	return &fakeTransport{hosts: hosts, calls: map[string]int{}}
}

func (ft *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ft.lock.Lock()
	defer ft.lock.Unlock()
	host := req.URL.Host
	idx := ft.calls[host]
	ft.calls[host]++
	queue := ft.hosts[host]
	if idx >= len(queue) {
		return nil, errors.New("unexpected request to " + host)
	}
	fr := queue[idx]
	resp := &http.Response{
		StatusCode: fr.status,
		Header:     http.Header{},
		Request:    req,
	}
	if fr.retryAfter != "" {
		resp.Header.Set("Retry-After", fr.retryAfter)
	}
	bodyErr := fr.bodyErr
	if bodyErr == nil {
		bodyErr = io.EOF
	}
	resp.Body = &resultBody{data: fr.body, err: bodyErr}
	return resp, nil
}

func newTestClient(ft *fakeTransport, hosts ...string) *Client {
	mc := &MediaConn{FetchedAt: time.Now(), TTL: 3600}
	for _, host := range hosts {
		mc.Hosts = append(mc.Hosts, MediaConnHost{Hostname: host})
	}
	return &Client{
		Log:            waLog.Noop,
		mediaHTTP:      &http.Client{Transport: ft},
		mediaConnCache: mc,
	}
}

func newTestTempFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "download-*")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func readTestFile(t *testing.T, f *os.File) []byte {
	t.Helper()
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("failed to read temp file: %v", err)
	}
	return data
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// failingTruncateFile is a File whose Truncate always fails.
type failingTruncateFile struct {
	*os.File
	err error
}

func (f failingTruncateFile) Truncate(int64) error { return f.err }

type encryptedMedia struct {
	key       []byte
	blob      []byte // ciphertext + mac, as served by the server
	plaintext []byte
	encHash   []byte
	fileHash  []byte
}

func makeEncryptedMedia(t *testing.T, plaintext []byte) encryptedMedia {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32)
	iv, cipherKey, macKey, _ := getMediaKeys(key, MediaImage)
	ciphertext, err := cbcutil.Encrypt(cipherKey, iv, plaintext)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	h := hmac.New(sha256.New, macKey)
	h.Write(iv)
	h.Write(ciphertext)
	blob := append(ciphertext, h.Sum(nil)[:mediaHMACLength]...)
	encHash := sha256.Sum256(blob)
	fileHash := sha256.Sum256(plaintext)
	return encryptedMedia{key, blob, plaintext, encHash[:], fileHash[:]}
}

func fiveFailures(last string) []fakeResponse {
	return []fakeResponse{
		unavailable("0"), unavailable("0"), unavailable("0"), unavailable("0"), unavailable(last),
	}
}

func TestDownloadRetriesToFile_AllAttemptsFail(t *testing.T) {
	media := makeEncryptedMedia(t, []byte("hello encrypted world"))
	for name, checksum := range map[string][]byte{"unencrypted": nil, "encrypted": media.encHash} {
		t.Run(name, func(t *testing.T) {
			// The last response asks for an hour of backoff: sleeping after the final attempt would hit the timeout.
			ft := newFakeTransport(map[string][]fakeResponse{"h0": fiveFailures("3600")})
			cli := newTestClient(ft, "h0")
			file := newTestTempFile(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			start := time.Now()
			mac, err := cli.downloadPossiblyEncryptedMediaWithRetriesToFile(ctx, "https://h0/x", checksum, file)
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("download slept after the final attempt: %s", elapsed)
			} else if mac != nil {
				t.Fatalf("unexpected mac: %x", mac)
			} else if !errors.Is(err, DownloadHTTPError{Response: &http.Response{StatusCode: 503}}) {
				t.Fatalf("expected 503 download error, got %v", err)
			}
			if ft.calls["h0"] != 5 {
				t.Fatalf("expected 5 requests to h0, got %d", ft.calls["h0"])
			}
		})
	}
}

func TestDownloadRetriesToFile_TruncatesStaleBytes(t *testing.T) {
	ft := newFakeTransport(map[string][]fakeResponse{"h0": {
		// First attempt writes a longer body, then fails mid-stream with a retryable error
		{status: 200, body: bytes.Repeat([]byte("x"), 64), bodyErr: timeoutErr{}},
		okResponse([]byte("short")),
	}})
	cli := newTestClient(ft, "h0")
	file := newTestTempFile(t)

	_, err := cli.downloadPossiblyEncryptedMediaWithRetriesToFile(context.Background(), "https://h0/x", nil, file)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ft.calls["h0"] != 2 {
		t.Fatalf("expected 2 requests to h0, got %d", ft.calls["h0"])
	}
	if got := readTestFile(t, file); !bytes.Equal(got, []byte("short")) {
		t.Fatalf("unexpected file content: %q", got)
	}
}

func TestDownloadRetriesToFile_ResetFailure(t *testing.T) {
	ft := newFakeTransport(map[string][]fakeResponse{"h0": {unavailable("0")}})
	cli := newTestClient(ft, "h0")
	truncateErr := errors.New("truncate failed")
	file := failingTruncateFile{newTestTempFile(t), truncateErr}

	_, err := cli.downloadPossiblyEncryptedMediaWithRetriesToFile(context.Background(), "https://h0/x", nil, file)
	if !errors.Is(err, truncateErr) {
		t.Errorf("reset error not preserved: %v", err)
	}
	if !errors.Is(err, DownloadHTTPError{Response: &http.Response{StatusCode: 503}}) {
		t.Errorf("download error not preserved: %v", err)
	}
	if ft.calls["h0"] != 1 {
		t.Errorf("expected 1 request to h0, got %d", ft.calls["h0"])
	}
}

func TestDownloadMediaWithPathToFile_FallbackAfterPartialWrite(t *testing.T) {
	plain := []byte("some unencrypted media content")
	plainHash := sha256.Sum256(plain)
	media := makeEncryptedMedia(t, bytes.Repeat([]byte("encrypted media! "), 20))

	t.Run("unencrypted", func(t *testing.T) {
		ft := newFakeTransport(map[string][]fakeResponse{
			// 64 bytes of garbage, longer than plain: only Truncate(0) removes the leftover tail
			"h0": {{status: 200, body: bytes.Repeat([]byte("garbage!"), 8), bodyErr: io.ErrUnexpectedEOF}},
			"h1": {okResponse(plain)},
		})
		cli := newTestClient(ft, "h0", "h1")
		file := newTestTempFile(t)
		err := cli.DownloadMediaWithPathToFile(context.Background(), "/p?a=b", nil, plainHash[:], nil, MediaImage, "", false, file)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ft.calls["h0"] != 1 {
			t.Fatalf("expected 1 requests to h0, got %d", ft.calls["h0"])
		}
		if ft.calls["h1"] != 1 {
			t.Fatalf("expected 1 requests to h1, got %d", ft.calls["h1"])
		}
		if got := readTestFile(t, file); !bytes.Equal(got, plain) {
			t.Fatalf("unexpected file content: want %q, got %q", plain, got)
		}
	})
	t.Run("encrypted", func(t *testing.T) {
		ft := newFakeTransport(map[string][]fakeResponse{
			"h0": {okResponse([]byte("short"))}, // <= mediaHMACLength bytes -> ErrTooShortFile
			"h1": {okResponse(media.blob)},
		})
		cli := newTestClient(ft, "h0", "h1")
		file := newTestTempFile(t)
		err := cli.DownloadMediaWithPathToFile(context.Background(), "/p?a=b", media.encHash, media.fileHash, media.key, MediaImage, "", false, file)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ft.calls["h0"] != 1 {
			t.Fatalf("expected 1 requests to h0, got %d", ft.calls["h0"])
		}
		if ft.calls["h1"] != 1 {
			t.Fatalf("expected 1 requests to h1, got %d", ft.calls["h1"])
		}
		if got := readTestFile(t, file); !bytes.Equal(got, media.plaintext) {
			t.Fatalf("unexpected file content: want %q, got %q", media.plaintext, got)
		}
	})
}

func TestDownloadMediaWithPathToFile_FallbackAfterExhaustedRetries(t *testing.T) {
	plain := []byte("some unencrypted media content")
	plainHash := sha256.Sum256(plain)
	media := makeEncryptedMedia(t, bytes.Repeat([]byte("encrypted media! "), 20))

	t.Run("unencrypted", func(t *testing.T) {
		ft := newFakeTransport(map[string][]fakeResponse{
			"h0": fiveFailures("0"),
			"h1": {okResponse(plain)},
		})
		cli := newTestClient(ft, "h0", "h1")
		file := newTestTempFile(t)
		err := cli.DownloadMediaWithPathToFile(context.Background(), "/p?a=b", nil, plainHash[:], nil, MediaImage, "", false, file)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ft.calls["h0"] != 5 {
			t.Fatalf("expected 5 requests to h0, got %d", ft.calls["h0"])
		}
		if got := readTestFile(t, file); !bytes.Equal(got, plain) {
			t.Fatalf("unexpected file content: want %q, got %q", plain, got)
		}
	})
	t.Run("encrypted", func(t *testing.T) {
		ft := newFakeTransport(map[string][]fakeResponse{
			"h0": fiveFailures("0"),
			"h1": {okResponse(media.blob)},
		})
		cli := newTestClient(ft, "h0", "h1")
		file := newTestTempFile(t)
		err := cli.DownloadMediaWithPathToFile(context.Background(), "/p?a=b", media.encHash, media.fileHash, media.key, MediaImage, "", false, file)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ft.calls["h0"] != 5 {
			t.Fatalf("expected 5 requests to h0, got %d", ft.calls["h0"])
		}
		if got := readTestFile(t, file); !bytes.Equal(got, media.plaintext) {
			t.Fatalf("unexpected file content: want %q, got %q", media.plaintext, got)
		}
	})
}
