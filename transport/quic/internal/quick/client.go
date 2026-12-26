package quick

import (
	"context"
	"crypto/tls"
	"net"

	quic "github.com/quic-go/quic-go"
)

// Dial creates a new QUIC connection
// it returns once the connection is established and secured with forward-secure keys
func Dial(addr string, tlsConfig *tls.Config, quicConfig *quic.Config) (net.Conn, error) {
	return DialContext(context.Background(), addr, tlsConfig, quicConfig)
}

func DialContext(ctx context.Context, addr string, tlsConfig *tls.Config, quicConfig *quic.Config) (net.Conn, error) {
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	if tlsConfig == nil {
		tlsConfig = &tls.Config{}
	}
	network := "udp4"
	if udpAddr.IP != nil && udpAddr.IP.To4() == nil {
		network = "udp6"
	}
	udpConn, err := net.ListenUDP(network, nil)
	if err != nil {
		return nil, err
	}

	if tlsConfig.ServerName == "" {
		tlsConfig = tlsConfig.Clone()
		tlsConfig.ServerName, _, _ = net.SplitHostPort(addr)
	}
	quicSession, err := quic.Dial(ctx, udpConn, udpAddr, tlsConfig, quicConfig)
	if err != nil {
		_ = udpConn.Close()
		return nil, err
	}

	stream, err := quicSession.OpenStreamSync(ctx)
	if err != nil {
		_ = quicSession.CloseWithError(0, "")
		_ = udpConn.Close()
		return nil, err
	}

	return &Conn{
		conn:       udpConn,
		ownsSocket: true,
		qconn:      quicSession,
		stream:     stream,
	}, nil
}
