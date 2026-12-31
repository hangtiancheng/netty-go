package tls

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hangtiancheng/netty-go/transport"
)

func TestLoopback(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	defer fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	opts, err := transport.ParseOptions(t.Context(), "127.0.0.1:0", WithOptions(&Options{TLS: &tls.Config{Certificates: fixture.TLS.Certificates}}))
	if err != nil {
		t.Fatal(err)
	}
	a, err := New().Listen(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	addr := a.(*tlsAcceptor).listener.Addr().String()
	clientOpts, err := transport.ParseOptions(t.Context(), addr, WithOptions(&Options{TLS: &tls.Config{RootCAs: roots}}))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	done := make(chan error, 1)
	go func() {
		c, err := a.Accept()
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		_ = c.SetDeadline(deadline)
		_, err = c.Write([]byte("abc"))
		done <- err
	}()
	client, err := New().Connect(clientOpts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(deadline)
	buf := make([]byte, 3)
	if _, err := io.ReadFull(client, buf); err != nil || string(buf) != "abc" {
		t.Fatalf("received %q: %v", buf, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
