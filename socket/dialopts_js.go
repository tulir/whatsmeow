package socket

import (
	"context"
	"errors"
	"net"

	"github.com/coder/websocket"
)

func (fs *FrameSocket) makeDialOptions() *websocket.DialOptions {
	return &websocket.DialOptions{}
}

func (fs *FrameSocket) dialTCP(context.Context, string) (net.Conn, error) {
	return nil, errors.New("raw TCP sockets are not supported on js/wasm")
}
