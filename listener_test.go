package netty

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/hangtiancheng/netty-go/transport"
)

func TestListenerCloseAndReuse(t *testing.T) {
	bs := NewBootstrap()
	defer bs.Shutdown()
	const url = "127.0.0.1:0"
	old := bs.Listen(url)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if err := old.Acquire(); !errors.Is(err, ErrServerClosed) {
		t.Fatalf("reopened closed listener: %v", err)
	}
	current := bs.Listen(url)
	if err := current.Acquire(); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	if got, _ := bs.(*bootstrap).listeners.Load(url); got != current {
		t.Fatal("stale Close removed replacement listener")
	}
	done := make(chan error, 1)
	current.Async(func(err error) { done <- err })
	_ = current.Close()
	select {
	case err := <-done:
		if !errors.Is(err, ErrServerClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Accept still blocked")
	}
}

func TestCancelListenerContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bs := NewBootstrap(WithContext(ctx))
	defer bs.Shutdown()
	l := bs.Listen("127.0.0.1:0")
	if err := l.Acquire(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	l.Async(func(err error) { done <- err })
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrServerClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Accept still blocked after cancel")
	}
}

func TestListenerWithSeparateContextFollowsBootstrap(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bs := NewBootstrap(WithContext(ctx))
	defer bs.Shutdown()
	l := bs.Listen("127.0.0.1:0", transport.WithContext(context.Background()))
	if err := l.Acquire(); err != nil {
		t.Fatal(err)
	}
	acceptor := l.(*listener).Acceptor()
	done := make(chan error, 1)
	go func() { _, err := acceptor.Accept(); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener ignores bootstrap cancellation")
	}
}

func TestShutdownWithSeparateChannelContext(t *testing.T) {
	bs := NewBootstrap(WithChannelHolder(nil))
	defer bs.Shutdown()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ch, err := bs.Connect(l.Addr().String(), transport.WithContext(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close(nil)
	bs.Shutdown()
	select {
	case <-ch.Context().Done():
	case <-time.After(time.Second):
		t.Fatal("channel ignores shutdown")
	}
}

func TestDuplicateListener(t *testing.T) {
	bs := NewBootstrap()
	defer bs.Shutdown()
	const addr = "127.0.0.1:0"
	first := bs.Listen(addr)
	if err := bs.Listen(addr).Sync(); err == nil {
		t.Fatal("duplicate listener accepted")
	}
	if err := first.Acquire(); err != nil {
		t.Fatal(err)
	}
	if first.Addr().(*net.TCPAddr).Port == 0 {
		t.Fatal("missing bound port")
	}
}
