package transport_test

import (
	"testing"

	"github.com/hangtiancheng/netty-go/transport"
	"github.com/hangtiancheng/netty-go/transport/kcp"
	"github.com/hangtiancheng/netty-go/transport/quic"
	"github.com/hangtiancheng/netty-go/transport/tcp"
	"github.com/hangtiancheng/netty-go/transport/tls"
	"github.com/hangtiancheng/netty-go/transport/udp"
	"github.com/hangtiancheng/netty-go/transport/websocket"
)

func TestInvalidOptions(t *testing.T) {
	for i, opt := range []transport.Option{nil, transport.WithContext(nil), tcp.WithOptions(nil), tls.WithOptions(nil), udp.WithOptions(nil), quic.WithOptions(nil), websocket.WithOptions(nil), kcp.WithOptions(nil), websocket.WithOptions(&websocket.Options{MaxFrameSize: -1})} {
		if _, err := transport.ParseOptions(t.Context(), "localhost:0", opt); err == nil {
			t.Errorf("option %d accepted", i)
		}
	}
	for _, addr := range []string{"", "/path", "tcp://"} {
		if _, err := transport.ParseOptions(t.Context(), addr); err == nil {
			t.Errorf("accepted %q", addr)
		}
	}
}

func TestInvalidKCPOptions(t *testing.T) {
	for _, change := range []func(*kcp.Options){
		func(o *kcp.Options) { o.Crypt = "aes" },
		func(o *kcp.Options) { o.Crypt = "unknown"; o.Key = "test" },
		func(o *kcp.Options) { o.DataShard = 1 },
		func(o *kcp.Options) { o.SndWnd = 0 },
	} {
		opts := *kcp.DefaultOptions
		change(&opts)
		if _, err := transport.ParseOptions(t.Context(), ":0", kcp.WithOptions(&opts)); err == nil {
			t.Error("invalid KCP settings accepted")
		}
	}
}

func TestOverlappingWebSocketRoutes(t *testing.T) {
	opts, err := transport.ParseOptions(t.Context(), ":0", websocket.WithOptions(&websocket.Options{Routers: []string{"/echo", "/echo"}}))
	if err != nil {
		t.Fatal(err)
	}
	if a, err := websocket.New().Listen(opts); err == nil {
		a.Close()
		t.Fatal("bad routes accepted")
	}
}
