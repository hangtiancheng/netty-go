package xhttp

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hangtiancheng/netty-go"
)

func TestServerCodec(t *testing.T) {
	finished := make(chan context.Context, 2)
	received := make(chan string, 1)
	bs := netty.NewBootstrap(netty.WithChildInitializer(func(ch netty.Channel) {
		ch.Pipeline().AddLast(ServerCodec(), Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			finished <- r.Context()
			_, _ = w.Write(append([]byte("hello "), body...))
		})))
	}), netty.WithClientInitializer(func(ch netty.Channel) {
		ch.Pipeline().AddLast(ClientCodec(), netty.InboundHandlerFunc(func(ctx netty.InboundContext, m netty.Message) {
			data, err := io.ReadAll(m.(*http.Response).Body)
			if err != nil {
				t.Error(err)
			}
			received <- string(data)
		}))
	}))
	defer bs.Shutdown()
	l := bs.Listen("127.0.0.1:0")
	if err := l.Acquire(); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	l.Async(func(err error) { stopped <- err })
	addr := l.Addr().String()
	ch, err := bs.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", "http://"+addr+"/", strings.NewReader("netty"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Write(req); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != "hello netty" {
			t.Fatal(got)
		}
	case err := <-stopped:
		t.Fatal(err)
	case <-time.After(3 * time.Second):
		t.Fatal("missing response")
	}
	select {
	case reqCtx := <-finished:
		select {
		case <-reqCtx.Done():
		case <-time.After(time.Second):
			t.Fatal("request context leaked")
		}
	case <-time.After(time.Second):
		t.Fatal("request context leaked")
	}

	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	_, err = io.WriteString(c, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\nExpect: 100-continue\r\nConnection: close\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(c)
	interim, err := http.ReadResponse(r, nil)
	if err != nil || interim.StatusCode != 100 {
		t.Fatalf("interim %v %v", interim, err)
	}
	if _, err := io.WriteString(c, "Go"); err != nil {
		t.Fatal(err)
	}
	final, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer final.Body.Close()
	data, err := io.ReadAll(final.Body)
	if err != nil || string(data) != "hello Go" {
		t.Fatalf("%q %v", data, err)
	}
}
