// Copyright (c) 2025 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package socket

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	waLog "go.mau.fi/whatsmeow/util/log"
)

type frameConn interface {
	read(ctx context.Context) ([]byte, error)
	write(ctx context.Context, data []byte) error
	close(code websocket.StatusCode) error
}

type wsFrameConn struct {
	conn *websocket.Conn
	log  waLog.Logger
}

func (c *wsFrameConn) read(ctx context.Context) ([]byte, error) {
	for {
		msgType, data, err := c.conn.Read(ctx)
		if err != nil {
			return nil, err
		} else if msgType != websocket.MessageBinary {
			c.log.Warnf("Got unexpected websocket message type %d", msgType)
			continue
		}
		return data, nil
	}
}

func (c *wsFrameConn) write(ctx context.Context, data []byte) error {
	return c.conn.Write(ctx, websocket.MessageBinary, data)
}

func (c *wsFrameConn) close(code websocket.StatusCode) error {
	if code > 0 {
		return c.conn.Close(code, "")
	}
	return c.conn.CloseNow()
}

type tcpFrameConn struct {
	conn      net.Conn
	buf       []byte
	writeLock sync.Mutex
}

func (c *tcpFrameConn) read(ctx context.Context) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	stop := context.AfterFunc(ctx, func() {
		_ = c.conn.SetReadDeadline(time.Now())
	})
	n, err := c.conn.Read(c.buf)
	if !stop() && err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	out := make([]byte, n)
	copy(out, c.buf[:n])
	return out, nil
}

func (c *tcpFrameConn) write(ctx context.Context, data []byte) error {
	c.writeLock.Lock()
	defer c.writeLock.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	stop := context.AfterFunc(ctx, func() {
		_ = c.conn.SetWriteDeadline(time.Now())
	})
	defer stop()
	for len(data) > 0 {
		n, err := c.conn.Write(data)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		data = data[n:]
	}
	return nil
}

func (c *tcpFrameConn) close(websocket.StatusCode) error {
	return c.conn.Close()
}

type FrameSocket struct {
	parentCtx context.Context
	cancelCtx context.Context
	cancel    context.CancelFunc
	conn      atomic.Pointer[frameConn]
	log       waLog.Logger
	lock      sync.Mutex

	URL         string
	HTTPHeaders http.Header
	HTTPClient  *http.Client

	Frames chan []byte
	Header []byte

	onDisconnect atomic.Pointer[func(ctx context.Context, remote bool)]
	closed       atomic.Bool

	incomingLength int
	receivedLength int
	incoming       []byte
	partialHeader  []byte
}

func NewFrameSocket(log waLog.Logger, client *http.Client) *FrameSocket {
	return &FrameSocket{
		log:    log,
		Header: WAConnHeader,
		Frames: make(chan []byte),

		URL: URL,
		HTTPHeaders: http.Header{
			"Origin":        {Origin},
			"Cache-Control": {"no-cache"},
			"Pragma":        {"no-cache"},
		},
		HTTPClient: client,
	}
}

func (fs *FrameSocket) IsConnected() bool {
	return fs.conn.Load() != nil
}

func (fs *FrameSocket) Close(code websocket.StatusCode) {
	fs.lock.Lock()
	defer fs.lock.Unlock()

	connPtr := fs.conn.Swap(nil)
	if connPtr == nil {
		return
	}

	fs.closed.Store(true)
	if err := (*connPtr).close(code); err != nil {
		if code > 0 {
			fs.log.Warnf("Error sending close to websocket: %v", err)
		} else {
			fs.log.Debugf("Error force closing websocket: %v", err)
		}
	}
	fs.cancel()
	fs.cancel = nil
	if onDisconnect := fs.onDisconnect.Swap(nil); onDisconnect != nil {
		go (*onDisconnect)(fs.parentCtx, code == 0)
	}
}

func (fs *FrameSocket) Connect(ctx context.Context) error {
	fs.lock.Lock()
	defer fs.lock.Unlock()
	if fs.conn.Load() != nil {
		return ErrSocketAlreadyOpen
	}
	fs.parentCtx = ctx
	fs.cancelCtx, fs.cancel = context.WithCancel(ctx)

	fs.log.Debugf("Dialing %s", fs.URL)
	var fc frameConn
	if strings.HasPrefix(fs.URL, "tcp://") {
		parsed, err := url.Parse(fs.URL)
		if err != nil || parsed.Host == "" {
			fs.cancel()
			if err == nil {
				err = errors.New("missing host in TCP URL")
			}
			return fmt.Errorf("%w: %w", ErrDialFailed, err)
		}
		tcpConn, err := fs.dialTCP(ctx, parsed.Host)
		if err != nil {
			fs.cancel()
			return fmt.Errorf("%w: %w", ErrDialFailed, err)
		}
		fc = &tcpFrameConn{conn: tcpConn, buf: make([]byte, 32*1024)}
	} else {
		conn, resp, err := websocket.Dial(ctx, fs.URL, fs.makeDialOptions())
		if err != nil {
			if resp != nil {
				err = ErrWithStatusCode{err, resp.StatusCode}
			}
			fs.cancel()
			return fmt.Errorf("%w: %w", ErrDialFailed, err)
		}
		conn.SetReadLimit(FrameMaxSize)
		fc = &wsFrameConn{conn: conn, log: fs.log}
	}

	fs.conn.Store(&fc)

	go fs.readPump(fc, ctx)
	return nil
}

func (fs *FrameSocket) Context() context.Context {
	return fs.cancelCtx
}

func (fs *FrameSocket) SendFrame(data []byte) error {
	connPtr := fs.conn.Load()
	if connPtr == nil {
		return ErrSocketClosed
	}
	dataLength := len(data)
	if dataLength >= FrameMaxSize {
		return fmt.Errorf("%w (got %d bytes, max %d bytes)", ErrFrameTooLarge, len(data), FrameMaxSize)
	}

	headerLength := len(fs.Header)
	// Whole frame is header + 3 bytes for length + data
	wholeFrame := make([]byte, headerLength+FrameLengthSize+dataLength)

	// Copy the header if it's there
	if fs.Header != nil {
		copy(wholeFrame[:headerLength], fs.Header)
		// We only want to send the header once
		fs.Header = nil
	}

	// Encode length of frame
	wholeFrame[headerLength] = byte(dataLength >> 16)
	wholeFrame[headerLength+1] = byte(dataLength >> 8)
	wholeFrame[headerLength+2] = byte(dataLength)

	// Copy actual frame data
	copy(wholeFrame[headerLength+FrameLengthSize:], data)

	return (*connPtr).write(fs.cancelCtx, wholeFrame)
}

func (fs *FrameSocket) frameComplete() {
	data := fs.incoming
	fs.incoming = nil
	fs.partialHeader = nil
	fs.incomingLength = 0
	fs.receivedLength = 0
	select {
	case fs.Frames <- data:
	case <-fs.cancelCtx.Done():
	}
}

func (fs *FrameSocket) processData(msg []byte) {
	for len(msg) > 0 {
		// This probably doesn't happen a lot (if at all), so the code is unoptimized
		if fs.partialHeader != nil {
			msg = append(fs.partialHeader, msg...)
			fs.partialHeader = nil
		}
		if fs.incoming == nil {
			if len(msg) >= FrameLengthSize {
				length := (int(msg[0]) << 16) + (int(msg[1]) << 8) + int(msg[2])
				fs.incomingLength = length
				msg = msg[FrameLengthSize:]
				fs.receivedLength = len(msg)
				if len(msg) >= length {
					fs.incoming = msg[:length]
					msg = msg[length:]
					fs.frameComplete()
				} else {
					fs.incoming = make([]byte, length)
					copy(fs.incoming, msg)
					msg = nil
				}
			} else {
				fs.log.Warnf("Received partial header (report if this happens often)")
				fs.partialHeader = msg
				msg = nil
			}
		} else {
			if fs.receivedLength+len(msg) >= fs.incomingLength {
				copy(fs.incoming[fs.receivedLength:], msg[:fs.incomingLength-fs.receivedLength])
				msg = msg[fs.incomingLength-fs.receivedLength:]
				fs.frameComplete()
			} else {
				copy(fs.incoming[fs.receivedLength:], msg)
				fs.receivedLength += len(msg)
				msg = nil
			}
		}
	}
}

func (fs *FrameSocket) readPump(conn frameConn, ctx context.Context) {
	fs.log.Debugf("Frame websocket read pump starting %p", fs)
	defer func() {
		fs.log.Debugf("Frame websocket read pump exiting %p", fs)
		go fs.Close(0)
	}()
	for {
		data, err := conn.read(ctx)
		if err != nil {
			// Ignore the error if the context has been closed
			if !fs.closed.Load() && !errors.Is(ctx.Err(), context.Canceled) {
				fs.log.Errorf("Error reading from websocket: %v", err)
			}
			return
		}
		fs.processData(data)
	}
}
