package kcp

import (
	"io"
	"testing"
	"time"

	"github.com/hangtiancheng/netty-go/transport"
)

func TestLoopback(t *testing.T) {
	opts, err := transport.ParseOptions(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a, err := New().Listen(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	l := a.(*kcpAcceptor).listener
	deadline := time.Now().Add(3 * time.Second)
	_ = l.SetDeadline(deadline)
	clientOpts, err := transport.ParseOptions(t.Context(), l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	client, err := New().Connect(clientOpts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(deadline)
	if _, err := client.Writev(transport.Buffers{[]byte("ab"), []byte("cd")}); err != nil {
		t.Fatal(err)
	}
	server, err := a.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	_ = server.SetDeadline(deadline)
	buf := make([]byte, 4)
	if _, err := io.ReadFull(server, buf); err != nil || string(buf) != "abcd" {
		t.Fatalf("received %q: %v", buf, err)
	}
}
