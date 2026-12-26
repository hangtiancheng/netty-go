// Package transport defines listener and connection contracts for stream and packet protocols.
package transport

import (
	"fmt"
	"net"
	"net/url"
)

// Addr alias to net.Addr
type Addr = net.Addr

// Buffers to optimize message merging
type Buffers = net.Buffers

// BuffersWriter defines writev for optimized syscall
type BuffersWriter interface {
	Writev(buffs Buffers) (int64, error)
}

// Transport defines a transport
type Transport interface {
	net.Conn

	// BuffersWriter for optimized syscall
	BuffersWriter

	// Flush flush buffer.
	Flush() error

	// RawTransport raw transport object.
	RawTransport() interface{}
}

// ReadErrorPolicy lets packet transports distinguish a message boundary
// from a permanent connection failure. Streams default to retryable timeouts.
type ReadErrorPolicy interface {
	TerminalReadError(error) bool
}

// Acceptor defines transport acceptor
type Acceptor interface {
	Addr() net.Addr
	Accept() (Transport, error)
	Close() error
}

// Factory defines transport factory
type Factory interface {

	// Schemes supported schemes.
	Schemes() Schemes

	// Connect to the peer with the specified address.
	Connect(options *Options) (Transport, error)

	// Listen for an address and accept the connection request.
	Listen(options *Options) (Acceptor, error)
}

// Schemes to define scheme list
type Schemes []string

// FixScheme to fix scheme
func (ss Schemes) FixScheme(u *url.URL) error {
	switch {
	case u == nil || len(ss) == 0:
		return fmt.Errorf("missing URL or transport schemes")
	case "" == u.Scheme:
		u.Scheme = ss[0]
	case !ss.Valid(u.Scheme):
		return fmt.Errorf("unexpected scheme: %s, available: %v", u.Scheme, ss)
	}
	return nil
}

// ValidURL to check url scheme
func (ss Schemes) ValidURL(address string) bool {
	u, err := url.Parse(address)
	if nil != err {
		return false
	}
	return ss.Valid(u.Scheme)
}

// Valid scheme
func (ss Schemes) Valid(scheme string) bool {
	return -1 != ss.indexOf(scheme)
}

// Add scheme
func (ss Schemes) Add(scheme string) Schemes {
	if -1 != ss.indexOf(scheme) {
		return ss
	}
	return append(ss, scheme)
}

// find scheme
func (ss Schemes) indexOf(scheme string) int {
	for index, s := range ss {
		if s == scheme {
			return index
		}
	}
	return -1
}
