// Package quick adapts a single QUIC stream to net.Conn.
package quick

import (
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	quic "github.com/quic-go/quic-go"
)

var _ net.Conn = &Conn{}

// Conn is a generic quic connection implements net.Conn.
type Conn struct {
	conn  *net.UDPConn
	qconn *quic.Conn

	stream     *quic.Stream
	ownsSocket bool
	once       sync.Once
	closed     atomic.Bool
	writeMu    sync.Mutex
	deadlineMu sync.Mutex
	wrote      bool
}

// Read implements the Conn Read method.
func (c *Conn) Read(b []byte) (int, error) {
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	return c.stream.Read(b)
}

// Write implements the Conn Write method.
func (c *Conn) Write(b []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	n, err := c.stream.Write(b)
	if n > 0 {
		c.wrote = true
	}
	return n, err
}

// LocalAddr returns the local network address.
func (c *Conn) LocalAddr() net.Addr {
	return c.qconn.LocalAddr()
}

// RemoteAddr returns the remote network address.
func (c *Conn) RemoteAddr() net.Addr {
	return c.qconn.RemoteAddr()
}

// Close interrupts local I/O and finishes the send stream. QUIC Write can
// return while the final bytes are still queued for transmission.
func (c *Conn) Close() (err error) {
	c.once.Do(func() {
		c.deadlineMu.Lock()
		c.closed.Store(true)
		_ = c.stream.SetWriteDeadline(time.Now())
		c.deadlineMu.Unlock()

		// quic-go prohibits concurrent Stream.Close and Stream.Write.
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
		if c.ownsSocket && !c.wrote {
			// A never-used client stream is invisible to the listener.
			err = c.shutdown()
			return
		}
		c.stream.CancelRead(0)
		if c.stream.Close() != nil {
			// The peer already canceled our send direction.
			err = c.shutdown()
			return
		}
		go c.linger()
	})
	return
}

func (c *Conn) linger() {
	// Stream.Context ends on local Close, before FIN is acknowledged.
	// Keep the session available for retransmissions until the peer exits.
	// Bound retention even if the peer sends keepalives indefinitely.
	select {
	case <-c.qconn.Context().Done():
	case <-time.After(30 * time.Second):
	}
	_ = c.shutdown()
}

func (c *Conn) shutdown() error {
	err := c.qconn.CloseWithError(0, "")
	if c.ownsSocket {
		_ = c.conn.Close()
	}
	return err
}

// SetDeadline sets the deadline associated with the stream. A zero time value disables the deadline.
func (c *Conn) SetDeadline(t time.Time) error {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	if c.closed.Load() {
		return net.ErrClosed
	}
	return c.stream.SetDeadline(t)
}

// SetReadDeadline implements the Conn SetReadDeadline method.
func (c *Conn) SetReadDeadline(t time.Time) error {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	if c.closed.Load() {
		return net.ErrClosed
	}
	return c.stream.SetReadDeadline(t)
}

// SetWriteDeadline implements the Conn SetWriteDeadline method.
func (c *Conn) SetWriteDeadline(t time.Time) error {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	if c.closed.Load() {
		return net.ErrClosed
	}
	return c.stream.SetWriteDeadline(t)
}

// SetReadBuffer sets the size of the operating system's receive buffer associated with the connection.
func (c *Conn) SetReadBuffer(bytes int) error {
	return c.conn.SetReadBuffer(bytes)
}

// SetWriteBuffer sets the size of the operating system's transmit buffer associated with the connection.
func (c *Conn) SetWriteBuffer(bytes int) error {
	return c.conn.SetWriteBuffer(bytes)
}

// SyscallConn returns a raw network connection. This implements the syscall.Conn interface.
func (c *Conn) SyscallConn() (syscall.RawConn, error) {
	return c.conn.SyscallConn()
}
