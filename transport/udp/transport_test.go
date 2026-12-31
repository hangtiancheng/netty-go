package udp

import (
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hangtiancheng/netty-go/transport"
)

func TestDatagramBoundariesAndReconnect(t *testing.T) {
	opts, err := transport.ParseOptions(t.Context(), "udp4://127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a, err := New().Listen(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	addr := a.(*udpAcceptor).listener.LocalAddr().(*net.UDPAddr)
	if !addr.IP.IsLoopback() {
		t.Errorf("listener bound to %v", addr)
	}
	opts, err = transport.ParseOptions(t.Context(), "udp4://"+addr.String())
	if err != nil {
		t.Fatal(err)
	}
	client, err := New().Connect(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))
	for _, msg := range []string{"first datagram", "second", "", string(make([]byte, 1024))} {
		if _, err := client.Write([]byte(msg)); err != nil {
			t.Fatal(err)
		}
		accepted := make(chan transport.Transport, 1)
		go func() { c, _ := a.Accept(); accepted <- c }()
		select {
		case server := <-accepted:
			if server == nil {
				t.Fatal("accept failed")
			}
			_ = server.SetDeadline(time.Now().Add(time.Second))
			got, err := io.ReadAll(server)
			if err != nil || string(got) != msg {
				t.Fatalf("server read %q, %v; want %q", got, err, msg)
			}
			if _, err := server.Write(got); err != nil {
				t.Fatal(err)
			}
			got, err = io.ReadAll(client)
			if err != nil || string(got) != msg {
				t.Fatalf("client read %q, %v; want %q", got, err, msg)
			}
			_ = server.Close()
			if _, err := server.Read(make([]byte, 1)); !errors.Is(err, net.ErrClosed) {
				t.Fatalf("closed read: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("datagram did not create a new session")
		}
	}
}

func TestSharedWriterWait(t *testing.T) {
	for _, reason := range []string{"deadline", "close"} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner := &udpAcceptor{
					writer:     make(chan struct{}, 1),
					incoming:   make(chan *udpServerTransport, 1),
					transports: make(map[string]*udpServerTransport),
				}
				owner.dispatch(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9000}, nil)
				peer, err := owner.Accept()
				if err != nil {
					t.Fatal(err)
				}
				owner.writer <- struct{}{}
				defer func() { <-owner.writer }()
				done := make(chan error, 1)
				go func() { _, err := peer.Write([]byte("test")); done <- err }()
				synctest.Wait()
				want := net.ErrClosed
				if reason == "deadline" {
					want = os.ErrDeadlineExceeded
					_ = peer.SetWriteDeadline(time.Now().Add(5 * time.Millisecond))
					synctest.Wait()
					_ = peer.SetWriteDeadline(time.Time{})
					time.Sleep(10 * time.Millisecond)
					synctest.Wait()
					select {
					case err := <-done:
						t.Fatalf("cleared deadline fired: %v", err)
					default:
					}
					_ = peer.SetWriteDeadline(time.Now().Add(20 * time.Millisecond))
				} else {
					_ = peer.Close()
				}
				select {
				case err := <-done:
					if !errors.Is(err, want) {
						t.Fatalf("got %v, want %v", err, want)
					}
				case <-time.After(500 * time.Millisecond):
					t.Fatal("still waiting for another peer's write")
				}
			})
		})
	}
}
