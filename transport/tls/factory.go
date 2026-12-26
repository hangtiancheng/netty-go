// Package tls wraps TCP connections with TLS using the tcp, tcp4 and tcp6 schemes.
package tls

import (
	"crypto/tls"
	"net"

	"github.com/hangtiancheng/netty-go/transport"
)

// New a tls transport factory
func New() transport.Factory {
	return new(tlsFactory)
}

type tlsFactory struct{}

func (t *tlsFactory) Schemes() transport.Schemes {
	return transport.Schemes{"tcp", "tcp4", "tcp6"}
}

func (t *tlsFactory) Connect(options *transport.Options) (transport.Transport, error) {

	if err := t.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	tlsOptions := FromContext(options.Context, DefaultOptions)

	dialer := tls.Dialer{Config: tlsOptions.TLS}
	conn, err := dialer.DialContext(options.Context, options.Address.Scheme, options.Address.Host)
	if nil != err {
		return nil, err
	}

	tt, err := newTlsTransport(conn.(*tls.Conn), tlsOptions, true)
	if nil != err {
		_ = conn.Close()
		return nil, err
	}
	return tt, nil
}

func (t *tlsFactory) Listen(options *transport.Options) (transport.Acceptor, error) {

	if err := t.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	tlsOptions := FromContext(options.Context, DefaultOptions)

	l, err := tls.Listen(options.Address.Scheme, options.Address.Host, tlsOptions.TLS)
	if nil != err {
		return nil, err
	}

	return &tlsAcceptor{listener: l, options: tlsOptions}, nil
}

type tlsAcceptor struct {
	listener net.Listener
	options  *Options
}

func (t *tlsAcceptor) Accept() (transport.Transport, error) {

	conn, err := t.listener.Accept()
	if nil != err {
		return nil, err
	}

	tt, err := newTlsTransport(conn.(*tls.Conn), t.options, false)
	if nil != err {
		_ = conn.Close()
		return nil, err
	}
	return tt, nil
}

func (t *tlsAcceptor) Close() error {
	return t.listener.Close()
}

func (a *tlsAcceptor) Addr() net.Addr { return a.listener.Addr() }
