package transport_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"testing"
	"time"

	"github.com/hangtiancheng/netty-go/internal/localcert"
	"github.com/hangtiancheng/netty-go/transport"
	"github.com/hangtiancheng/netty-go/transport/quic"
	"github.com/hangtiancheng/netty-go/transport/tcp"
)

func TestBufferedStreams(t *testing.T) {
	for _, factory := range []transport.Factory{tcp.New(), quic.New()} {
		t.Run(factory.Schemes()[0], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			config := *tcp.DefaultOption
			config.ReadBufferSize, config.WriteBufferSize = 128, 128
			serverOpt, clientOpt := tcp.WithOptions(&config), tcp.WithOptions(&config)
			if factory.Schemes().Valid("quic") {
				cert, err := localcert.New()
				if err != nil {
					t.Fatal(err)
				}
				leaf, err := x509.ParseCertificate(cert.Certificate[0])
				if err != nil {
					t.Fatal(err)
				}
				roots := x509.NewCertPool()
				roots.AddCert(leaf)
				protocols := []string{"netty-test"}
				serverOpt = quic.WithOptions(&quic.Options{TLS: &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: protocols}, ReadBufferSize: 128})
				clientOpt = quic.WithOptions(&quic.Options{TLS: &tls.Config{RootCAs: roots, NextProtos: protocols}, WriteBufferSize: 128})
			}
			opts, err := transport.ParseOptions(ctx, "127.0.0.1:0", serverOpt)
			if err != nil {
				t.Fatal(err)
			}
			listener, err := factory.Listen(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
			defer stop()
			opts, err = transport.ParseOptions(ctx, listener.Addr().String(), clientOpt)
			if err != nil {
				t.Fatal(err)
			}
			client, err := factory.Connect(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			deadline, _ := ctx.Deadline()
			_ = client.SetDeadline(deadline)
			if n, err := client.Writev(transport.Buffers{[]byte("netty"), []byte("-go")}); n != 8 || err != nil {
				t.Fatalf("write %d %v", n, err)
			}
			if err := client.Flush(); err != nil {
				t.Fatal(err)
			}
			peer, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			_ = peer.SetDeadline(deadline)
			buf := make([]byte, 8)
			if _, err := io.ReadFull(peer, buf); err != nil || string(buf) != "netty-go" {
				t.Fatalf("read %q %v", buf, err)
			}
		})
	}
}
