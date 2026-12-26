package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec/format"
	"github.com/hangtiancheng/netty-go/codec/frame"
	"github.com/hangtiancheng/netty-go/transport/websocket"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP and WebSocket listen address")
	flag.Parse()
	bs, l := newChatServer(*addr)
	defer bs.Shutdown()
	if err := l.Sync(); err != nil && err != netty.ErrServerClosed {
		log.Fatal(err)
	}
}

func newChatServer(addr string) (netty.Bootstrap, netty.Listener) {
	opts := *websocket.DefaultOptions
	opts.MaxFrameSize = 16 << 10
	opts.CheckUTF8 = true
	opts.ServeMux = http.NewServeMux()
	opts.ServeMux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})
	opts.ServeMux.HandleFunc("GET /chat.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(chatCSS)
	})
	sessions := NewManager()
	setup := func(ch netty.Channel) {
		ch.Pipeline().AddLast(frame.PacketCodec(128), format.JSONCodec(true, false), sessions, chatHandler{sessions})
	}
	bs := netty.NewBootstrap(netty.WithChildInitializer(setup), netty.WithTransport(websocket.New()), netty.WithChannel(netty.NewAsyncWriteChannel(64, false)))
	return bs, bs.Listen(addr+"/chat", websocket.WithOptions(&opts))
}

type chatHandler struct{ sessions Manager }

func (h chatHandler) HandleRead(ctx netty.InboundContext, m netty.Message) {
	cmd, _ := m.(map[string]any)
	name, _ := cmd["name"].(string)
	message, _ := cmd["message"].(string)
	name = strings.TrimSpace(name)
	message = strings.TrimSpace(message)
	if name == "" || message == "" || utf8.RuneCountInString(name) > 24 || utf8.RuneCountInString(message) > 2000 {
		return
	}
	h.sessions.Broadcast(map[string]any{"id": ctx.Channel().ID(), "name": name, "message": message})
}
