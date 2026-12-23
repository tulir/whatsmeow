//go:build !js

package socket

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/net/proxy"
)

func (fs *FrameSocket) makeDialOptions() *websocket.DialOptions {
	return &websocket.DialOptions{
		HTTPClient:      fs.HTTPClient,
		HTTPHeader:      fs.HTTPHeaders,
		CompressionMode: websocket.CompressionContextTakeover,
	}
}

type dialFuncAdapter func(ctx context.Context, network, addr string) (net.Conn, error)

func (f dialFuncAdapter) Dial(network, addr string) (net.Conn, error) {
	return f(context.Background(), network, addr)
}

func (f dialFuncAdapter) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f(ctx, network, addr)
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func (fs *FrameSocket) dialTCP(ctx context.Context, addr string) (net.Conn, error) {
	dial := (&net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	var tr *http.Transport
	if fs.HTTPClient != nil && fs.HTTPClient.Transport != nil {
		tr, _ = fs.HTTPClient.Transport.(*http.Transport)
	} else {
		tr, _ = http.DefaultTransport.(*http.Transport)
	}
	if tr != nil && tr.DialContext != nil {
		dial = tr.DialContext
	}
	if tr == nil || tr.Proxy == nil {
		return dial(ctx, "tcp", addr)
	}
	connectReq := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Scheme: "https", Host: addr},
		Host:   addr,
		Header: make(http.Header),
	}
	proxyURL, err := tr.Proxy(connectReq)
	if err != nil {
		return nil, err
	} else if proxyURL == nil {
		return dial(ctx, "tcp", addr)
	}
	switch proxyURL.Scheme {
	case "socks5", "socks5h":
		d, err := proxy.FromURL(proxyURL, dialFuncAdapter(dial))
		if err != nil {
			return nil, err
		}
		if cd, ok := d.(proxy.ContextDialer); ok {
			return cd.DialContext(ctx, "tcp", addr)
		}
		return d.Dial("tcp", addr)
	case "http", "https":
		proxyAddr := proxyURL.Host
		if _, _, splitErr := net.SplitHostPort(proxyAddr); splitErr != nil {
			if proxyURL.Scheme == "https" {
				proxyAddr = net.JoinHostPort(proxyAddr, "443")
			} else {
				proxyAddr = net.JoinHostPort(proxyAddr, "80")
			}
		}
		conn, err := dial(ctx, "tcp", proxyAddr)
		if err != nil {
			return nil, err
		}
		handshakeTimeout := tr.TLSHandshakeTimeout
		if handshakeTimeout <= 0 {
			handshakeTimeout = 30 * time.Second
		}
		if proxyURL.Scheme == "https" {
			var tlsCfg *tls.Config
			if tr.TLSClientConfig != nil {
				tlsCfg = tr.TLSClientConfig.Clone()
			} else {
				tlsCfg = &tls.Config{}
			}
			if tlsCfg.ServerName == "" {
				tlsCfg.ServerName = proxyURL.Hostname()
			}
			tlsCtx, tlsCancel := context.WithTimeout(ctx, handshakeTimeout)
			tlsConn := tls.Client(conn, tlsCfg)
			err = tlsConn.HandshakeContext(tlsCtx)
			tlsCancel()
			if err != nil {
				_ = conn.Close()
				return nil, err
			}
			conn = tlsConn
		}
		if tr.GetProxyConnectHeader != nil {
			hdr, err := tr.GetProxyConnectHeader(ctx, proxyURL, addr)
			if err != nil {
				_ = conn.Close()
				return nil, err
			}
			for k, vals := range hdr {
				connectReq.Header[k] = append([]string(nil), vals...)
			}
		} else if tr.ProxyConnectHeader != nil {
			for k, vals := range tr.ProxyConnectHeader {
				connectReq.Header[k] = append([]string(nil), vals...)
			}
		}
		if proxyURL.User != nil {
			password, _ := proxyURL.User.Password()
			auth := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + password))
			connectReq.Header.Set("Proxy-Authorization", "Basic "+auth)
		}
		connectCtx, connectCancel := context.WithTimeout(ctx, handshakeTimeout)
		stop := context.AfterFunc(connectCtx, func() {
			_ = conn.Close()
		})
		if err = connectReq.Write(conn); err != nil {
			stop()
			connectCancel()
			_ = conn.Close()
			if connectCtx.Err() != nil {
				return nil, connectCtx.Err()
			}
			return nil, err
		}
		br := bufio.NewReader(conn)
		resp, err := http.ReadResponse(br, connectReq)
		if !stop() {
			connectCancel()
			_ = conn.Close()
			if connectCtx.Err() != nil {
				return nil, connectCtx.Err()
			}
			return nil, err
		}
		connectCancel()
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			_ = conn.Close()
			return nil, ErrWithStatusCode{
				error:      fmt.Errorf("proxy CONNECT returned %s", resp.Status),
				StatusCode: resp.StatusCode,
			}
		}
		if br.Buffered() > 0 {
			return &bufferedConn{Conn: conn, r: br}, nil
		}
		return conn, nil
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", proxyURL.Scheme)
	}
}
