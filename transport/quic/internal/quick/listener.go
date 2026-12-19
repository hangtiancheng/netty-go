package quick

import (
	"context"
	"crypto/tls"
	"net"
	"sync"

	"github.com/quic-go/quic-go"
)

type listener struct {
	conn       *net.UDPConn
	quicServer *quic.Listener
	ctx        context.Context
	cancel     context.CancelCauseFunc
	ready      chan *Conn
	once       sync.Once
}

var _ net.Listener = &listener{}

// Listen creates a QUIC listener on the given network interface
func Listen(network, laddr string, tlsConfig *tls.Config, quicConfig *quic.Config) (net.Listener, error) {
	udpAddr, err := net.ResolveUDPAddr(network, laddr)
	if err != nil {
		return nil, &net.OpError{Op: "listen", Net: network, Source: nil, Addr: nil, Err: err}
	}
	conn, err := net.ListenUDP(network, udpAddr)
	if err != nil {
		return nil, err
	}

	ln, err := quic.Listen(conn, tlsConfig, quicConfig)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	s := &listener{conn: conn, quicServer: ln, ctx: ctx, cancel: cancel, ready: make(chan *Conn)}
	go s.acceptLoop()
	return s, nil
}

// Opening a stream is only visible to the server after the first write.
// Wait for that write independently for each established session.
func (s *listener) acceptLoop() {
	for {
		session, err := s.quicServer.Accept(s.ctx)
		if err != nil {
			s.cancel(err)
			return
		}
		go s.awaitStream(session)
	}
}

func (s *listener) awaitStream(session *quic.Conn) {
	stream, err := session.AcceptStream(s.ctx)
	if err == nil {
		select {
		case s.ready <- &Conn{conn: s.conn, qconn: session, stream: stream}:
			return
		case <-session.Context().Done():
		case <-s.ctx.Done():
		}
	}
	_ = session.CloseWithError(0, "")
}

func (s *listener) Accept() (net.Conn, error) {
	select {
	case c := <-s.ready:
		return c, nil
	case <-s.ctx.Done():
		return nil, context.Cause(s.ctx)
	}
}

func (s *listener) Close() (err error) {
	s.once.Do(func() {
		s.cancel(net.ErrClosed)
		err = s.quicServer.Close()
		_ = s.conn.Close()
	})
	return
}

// Addr returns the listener's network address.
func (s *listener) Addr() net.Addr {
	return s.quicServer.Addr()
}
