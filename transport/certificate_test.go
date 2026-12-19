package transport_test

import (
	"testing"

	"github.com/hangtiancheng/netty-go/transport"
	"github.com/hangtiancheng/netty-go/transport/quic"
	"github.com/hangtiancheng/netty-go/transport/tls"
	"github.com/hangtiancheng/netty-go/transport/websocket"
)

func TestInvalidCertificateOptions(t *testing.T) {
	for name, option := range map[string]transport.Option{
		"tls":       tls.WithOptions(&tls.Options{CertFile: "missing-cert.pem", KeyFile: "missing-key.pem"}),
		"quic":      quic.WithOptions(&quic.Options{CertFile: "missing-cert.pem", KeyFile: "missing-key.pem"}),
		"websocket": websocket.WithOptions(&websocket.Options{CertFile: "missing-cert.pem", KeyFile: "missing-key.pem"}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := transport.ParseOptions(t.Context(), "127.0.0.1:0", option); err == nil {
				t.Fatal("expected certificate error")
			}
		})
	}
}
