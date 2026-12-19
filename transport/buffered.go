package transport

import (
	"bufio"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

func NewTransport(conn net.Conn, readSize, writeSize int) Transport {
	var t Transport = &rawConn{Conn: conn}
	if writeSize > 0 {
		t = &bufWriteConn{Transport: t, writer: bufio.NewWriterSize(conn, writeSize)}
	}
	if readSize > 0 {
		t = &bufReadConn{Transport: t, reader: bufio.NewReaderSize(conn, readSize)}
	}
	return t
}

type bufReadConn struct {
	Transport
	mu     sync.Mutex
	reader *bufio.Reader
}

func (br *bufReadConn) Read(b []byte) (n int, err error) {
	br.mu.Lock()
	defer br.mu.Unlock()
	return br.reader.Read(b)
}

type bufWriteConn struct {
	Transport
	mu     sync.Mutex
	closed atomic.Bool
	writer *bufio.Writer
}

func (bw *bufWriteConn) Write(b []byte) (n int, err error) {
	bw.mu.Lock()
	defer bw.mu.Unlock()
	if bw.closed.Load() {
		return 0, net.ErrClosed
	}
	return bw.writer.Write(b)
}

func (bw *bufWriteConn) Writev(buffs Buffers) (int64, error) {
	bw.mu.Lock()
	defer bw.mu.Unlock()
	if bw.closed.Load() {
		return 0, net.ErrClosed
	}
	return buffs.WriteTo(bw.writer)
}

func (bw *bufWriteConn) Flush() error {
	bw.mu.Lock()
	defer bw.mu.Unlock()
	if bw.closed.Load() {
		return net.ErrClosed
	}
	return bw.writer.Flush()
}

func (bw *bufWriteConn) Close() error {
	if bw.closed.Swap(true) {
		return nil
	}
	// A concurrent write or flush may be blocked in the socket. Closing the
	// socket must interrupt it without touching its bufio.Writer.
	if !bw.mu.TryLock() {
		return bw.Transport.Close()
	}
	defer bw.mu.Unlock()
	if bw.writer.Buffered() > 0 {
		_ = bw.SetWriteDeadline(time.Now().Add(time.Second))
		if err := bw.writer.Flush(); err != nil {
			_ = bw.Transport.Close()
			return err
		}
	}
	return bw.Transport.Close()
}

type rawConn struct {
	net.Conn
}

func (r *rawConn) Writev(buffs Buffers) (int64, error) {
	return buffs.WriteTo(r.Conn)
}

func (r *rawConn) Flush() error              { return nil }
func (r *rawConn) RawTransport() interface{} { return r.Conn }
