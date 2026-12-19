package quick

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestIndependentStreamsAndShutdown(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	defer fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	protocols := []string{"netty-test"}
	l, err := Listen("udp", "127.0.0.1:0", &tls.Config{Certificates: fixture.TLS.Certificates, NextProtos: protocols}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr := l.Addr().String()
	dial := func() net.Conn {
		c, err := Dial(addr, &tls.Config{RootCAs: roots, NextProtos: protocols, ServerName: "127.0.0.1"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	// A completed handshake without stream data must not block later peers.
	idle := dial()
	defer idle.Close()
	client := dial()
	if _, err := client.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	go func() { c, _ := l.Accept(); accepted <- c }()
	select {
	case server := <-accepted:
		if server == nil {
			t.Fatal("accept failed")
		}
		defer server.Close()
		if _, err := io.ReadFull(server, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		if err := server.SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := server.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stream deadline: %v", err)
		}
		if err := server.SetReadDeadline(time.Time{}); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := server.Read(make([]byte, 1)); done <- err }()
		_ = server.Close()
		select {
		case err := <-done:
			if err == nil {
				t.Error("read succeeded after close")
			}
		case <-time.After(time.Second):
			t.Fatal("Close did not unblock Read")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("idle session blocked accept")
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	rebound, err := net.ListenPacket("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = rebound.Close()
}

func TestCloseDeliversStreamBeforeEOF(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	defer fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	protocols := []string{"netty-test"}
	l, err := Listen("udp", "127.0.0.1:0", &tls.Config{Certificates: fixture.TLS.Certificates, NextProtos: protocols}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	connect := func(t *testing.T) (net.Conn, net.Conn) {
		t.Helper()
		client, err := Dial(l.Addr().String(), &tls.Config{RootCAs: roots, NextProtos: protocols}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		if _, err = client.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		server, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = server.Close() })
		if _, err = io.ReadFull(server, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		return client, server
	}
	for _, sender := range []string{"server", "client"} {
		t.Run(sender, func(t *testing.T) {
			client, server := connect(t)
			src, dst := server, client
			if sender == "client" {
				src, dst = client, server
			}
			_ = dst.SetReadDeadline(time.Now().Add(3 * time.Second))
			want := []byte("pending response")
			if _, err := src.Write(want); err != nil {
				t.Fatal(err)
			}
			if err := src.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(dst)
			if err != nil || string(got) != string(want) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}

	t.Run("blocked writer", func(t *testing.T) {
		client, server := connect(t)
		_ = server.SetReadDeadline(time.Now().Add(3 * time.Second))
		done := make(chan error, 1)
		go func() { _, err := client.Write(make([]byte, 2<<20)); done <- err }()
		if _, err := io.ReadFull(server, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		go client.Close()
		select {
		case err := <-done:
			if err == nil {
				t.Error("expected interrupted write")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Close blocked on Write")
		}
	})
}
