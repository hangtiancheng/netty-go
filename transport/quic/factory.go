// Package quic provides one bidirectional stream per QUIC connection.
package quic

import (
	"net"

	"github.com/hangtiancheng/netty-go/transport"
	"github.com/hangtiancheng/netty-go/transport/quic/internal/quick"
)

// New quic transport factory
func New() transport.Factory {
	return new(quicFactory)
}

type quicFactory struct{}

func (qf *quicFactory) Schemes() transport.Schemes {
	return transport.Schemes{"quic"}
}

func (qf *quicFactory) Connect(options *transport.Options) (transport.Transport, error) {

	if err := qf.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	quicOptions := FromContext(options.Context, DefaultOptions)

	conn, err := quick.DialContext(options.Context, options.Address.Host, quicOptions.TLS, quicOptions.Config)
	if nil != err {
		return nil, err
	}

	tt, err := newQuicTransport(conn, quicOptions, true)
	if nil != err {
		_ = conn.Close()
		return nil, err
	}
	return tt, nil
}

func (qf *quicFactory) Listen(options *transport.Options) (transport.Acceptor, error) {

	if err := qf.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	quicOptions := FromContext(options.Context, DefaultOptions)

	l, err := quick.Listen("udp", options.Address.Host, quicOptions.TLS, quicOptions.Config)
	if nil != err {
		return nil, err
	}

	return &quicAcceptor{listener: l, options: quicOptions}, nil
}

type quicAcceptor struct {
	listener net.Listener
	options  *Options
}

func (q *quicAcceptor) Accept() (transport.Transport, error) {

	conn, err := q.listener.Accept()
	if nil != err {
		return nil, err
	}

	tt, err := newQuicTransport(conn, q.options, false)
	if nil != err {
		_ = conn.Close()
		return nil, err
	}
	return tt, nil
}

func (q *quicAcceptor) Close() error {
	return q.listener.Close()
}

func (a *quicAcceptor) Addr() net.Addr { return a.listener.Addr() }
