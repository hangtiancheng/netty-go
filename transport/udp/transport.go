package udp

import (
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/hangtiancheng/netty-go/transport"
)

// packetReader reports EOF at the end of each datagram, including empty
// ones. PacketCodec may need several reads to consume a single datagram.
type packetReader struct {
	mu      sync.Mutex
	pending []byte
}

func (r *packetReader) read(p []byte, next func() ([]byte, error)) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending == nil {
		data, err := next()
		if err != nil {
			return 0, err
		}
		r.pending = data
	}
	n := copy(p, r.pending)
	if n == len(r.pending) {
		r.pending = nil
		return n, io.EOF
	}
	r.pending = r.pending[n:]
	return n, nil
}

func newUDPClientTransport(conn *net.UDPConn) *udpClientTransport {
	return &udpClientTransport{UDPConn: conn}
}

type udpClientTransport struct {
	*net.UDPConn
	reader packetReader
	buf    []byte
}

func (u *udpClientTransport) Read(p []byte) (int, error) {
	return u.reader.read(p, func() ([]byte, error) {
		if u.buf == nil {
			u.buf = make([]byte, 65535)
		}
		n, err := u.UDPConn.Read(u.buf)
		return u.buf[:n], err
	})
}

func (u *udpClientTransport) Writev(buffs transport.Buffers) (int64, error) {
	return writePackets(u, buffs)
}

func (u *udpClientTransport) Flush() error              { return nil }
func (u *udpClientTransport) RawTransport() interface{} { return u.UDPConn }

type udpServerTransport struct {
	*net.UDPConn
	owner         *udpAcceptor
	raddr         *net.UDPAddr
	receivedQueue chan []byte
	closed        chan struct{}
	reader        packetReader

	// Deadlines belong to this peer, not the shared listening socket.
	mu                          sync.Mutex
	readDeadline, writeDeadline time.Time
	changed                     chan struct{}
	writing                     bool
}

func (u *udpServerTransport) RemoteAddr() net.Addr { return u.raddr }

func (u *udpServerTransport) Writev(buffs transport.Buffers) (int64, error) {
	return writePackets(u, buffs)
}

// Writer admission shares the same deadline notifications as nextPacket.
// Only the peer holding the slot may touch the socket's write deadline.
func (u *udpServerTransport) acquireWriter() error {
	for {
		u.mu.Lock()
		deadline, changed := u.writeDeadline, u.changed
		u.mu.Unlock()
		var timeout <-chan time.Time
		if !deadline.IsZero() {
			if !deadline.After(time.Now()) {
				return os.ErrDeadlineExceeded
			}
			timeout = time.After(time.Until(deadline))
		}
		select {
		case <-u.closed:
			return net.ErrClosed
		case <-changed:
		case <-timeout:
		case u.owner.writer <- struct{}{}:
			return nil
		}
	}
}

func (u *udpServerTransport) Write(data []byte) (int, error) {
	if err := u.acquireWriter(); err != nil {
		return 0, err
	}
	defer func() { <-u.owner.writer }()
	u.mu.Lock()
	select {
	case <-u.closed:
		u.mu.Unlock()
		return 0, net.ErrClosed
	default:
	}
	if err := u.UDPConn.SetWriteDeadline(u.writeDeadline); err != nil {
		u.mu.Unlock()
		return 0, err
	}
	u.writing = true
	u.mu.Unlock()
	n, err := u.UDPConn.WriteToUDP(data, u.raddr)
	u.mu.Lock()
	u.writing = false
	_ = u.UDPConn.SetWriteDeadline(time.Time{})
	u.mu.Unlock()
	return n, err
}

func (u *udpServerTransport) Read(p []byte) (int, error) {
	select {
	case <-u.closed:
		return 0, net.ErrClosed
	default:
	}
	return u.reader.read(p, u.nextPacket)
}

func (u *udpServerTransport) nextPacket() ([]byte, error) {
	for {
		u.mu.Lock()
		deadline, changed := u.readDeadline, u.changed
		u.mu.Unlock()
		var timeout <-chan time.Time
		if !deadline.IsZero() {
			if !deadline.After(time.Now()) {
				return nil, os.ErrDeadlineExceeded
			}
			timeout = time.After(time.Until(deadline))
		}
		select {
		case <-u.closed:
			return nil, net.ErrClosed
		case <-changed:
			continue
		case <-timeout:
			continue
		case pkt := <-u.receivedQueue:
			return pkt, nil
		}
	}
}

func (u *udpServerTransport) SetReadDeadline(t time.Time) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.readDeadline = t
	close(u.changed)
	u.changed = make(chan struct{})
	return nil
}

func (u *udpServerTransport) SetWriteDeadline(t time.Time) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.writeDeadline = t
	close(u.changed)
	u.changed = make(chan struct{})
	if u.writing {
		return u.UDPConn.SetWriteDeadline(t)
	}
	return nil
}

func (u *udpServerTransport) SetDeadline(t time.Time) error {
	_ = u.SetReadDeadline(t)
	return u.SetWriteDeadline(t)
}

func (u *udpServerTransport) Flush() error              { return nil }
func (u *udpServerTransport) RawTransport() interface{} { return u.UDPConn }

func (u *udpServerTransport) Close() error {
	u.owner.mu.Lock()
	defer u.owner.mu.Unlock()
	key := u.raddr.String()
	if u.owner.transports[key] == u {
		delete(u.owner.transports, key)
		close(u.closed)
		u.mu.Lock()
		if u.writing {
			_ = u.UDPConn.SetWriteDeadline(time.Now())
		}
		u.mu.Unlock()
	}
	return nil
}

// net.Buffers.WriteTo may combine slices into one UDP datagram via writev.
func writePackets(w io.Writer, packets transport.Buffers) (int64, error) {
	var total int64
	for _, p := range packets {
		n, err := w.Write(p)
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (*udpServerTransport) TerminalReadError(err error) bool { return terminalRead(err) }
func (*udpClientTransport) TerminalReadError(err error) bool { return terminalRead(err) }

func terminalRead(err error) bool {
	var ne net.Error
	return err != io.EOF && (!errors.As(err, &ne) || !ne.Timeout())
}
