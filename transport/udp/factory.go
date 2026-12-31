// Package udp maps UDP source addresses to logical sessions on a shared socket.
package udp

import (
	"bytes"
	"fmt"
	"net"
	"sync"

	"github.com/hangtiancheng/netty-go/transport"
	"github.com/libp2p/go-reuseport"
)

// New udp transport factory
func New() transport.Factory {
	return new(udpFactory)
}

type udpFactory struct{}

func (*udpFactory) Schemes() transport.Schemes {
	return transport.Schemes{"udp", "udp4", "udp6"}
}

func (u *udpFactory) Connect(options *transport.Options) (transport.Transport, error) {

	if err := u.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	udpOptions := FromContext(options.Context, DefaultOptions)

	d := net.Dialer{}
	if udpOptions.ReusePort {
		d.Control = reuseport.Control
	}

	conn, err := d.DialContext(options.Context, options.Address.Scheme, options.Address.Host)
	if nil != err {
		return nil, err
	}

	return newUDPClientTransport(conn.(*net.UDPConn)), nil
}

func (u *udpFactory) Listen(options *transport.Options) (transport.Acceptor, error) {

	if err := u.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	udpOptions := FromContext(options.Context, DefaultOptions)

	if udpOptions.MaxPacketSize <= 0 || udpOptions.MaxBacklog < 0 {
		return nil, fmt.Errorf("invalid UDP packet size or backlog")
	}
	lc := net.ListenConfig{}
	if udpOptions.ReusePort {
		lc.Control = reuseport.Control
	}

	l, err := lc.ListenPacket(options.Context, options.Address.Scheme, options.Address.Host)
	if nil != err {
		return nil, err
	}

	ua := &udpAcceptor{
		listener:   l.(*net.UDPConn),
		options:    udpOptions,
		transports: make(map[string]*udpServerTransport),
		incoming:   make(chan *udpServerTransport, udpOptions.MaxBacklog),
		closed:     make(chan struct{}),
		writer:     make(chan struct{}, 1),
	}

	go ua.mainLoop()
	return ua, nil
}

type udpAcceptor struct {
	listener   *net.UDPConn
	options    *Options
	transports map[string]*udpServerTransport
	incoming   chan *udpServerTransport
	closed     chan struct{}
	mu         sync.Mutex
	writer     chan struct{}
	once       sync.Once
}

func (u *udpAcceptor) Accept() (transport.Transport, error) {

	select {
	case <-u.closed:
		return nil, net.ErrClosed
	case t := <-u.incoming:
		select {
		case <-u.closed:
			return nil, net.ErrClosed
		default:
			return t, nil
		}
	}
}

func (u *udpAcceptor) Close() (err error) {
	u.once.Do(func() {
		close(u.closed)
		err = u.listener.Close()
		u.mu.Lock()
		defer u.mu.Unlock()
		for key, t := range u.transports {
			delete(u.transports, key)
			close(t.closed)
		}
	})
	return
}

func (u *udpAcceptor) mainLoop() {
	defer u.Close()
	// One extra byte distinguishes oversized datagrams from exact fits.
	limit := min(int(u.options.MaxPacketSize), 65535)
	buf := make([]byte, limit+1)
	for {
		n, addr, err := u.listener.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n <= limit {
			u.dispatch(addr, buf[:n])
		}
	}
}

func (u *udpAcceptor) dispatch(addr *net.UDPAddr, data []byte) {
	u.mu.Lock()
	defer u.mu.Unlock()
	select {
	case <-u.closed:
		return
	default:
	}
	key := addr.String()
	t := u.transports[key]
	if t == nil {
		t = &udpServerTransport{UDPConn: u.listener, owner: u, raddr: addr,
			receivedQueue: make(chan []byte, 128), closed: make(chan struct{}), changed: make(chan struct{})}
		select {
		case u.incoming <- t:
			u.transports[key] = t
		default:
			return
		}
	}
	// A slow peer must not prevent the listener from serving other peers.
	select {
	case t.receivedQueue <- bytes.Clone(data):
	default:
	}
}

func (a *udpAcceptor) Addr() net.Addr { return a.listener.LocalAddr() }
