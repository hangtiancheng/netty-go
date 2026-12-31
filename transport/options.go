package transport

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/hangtiancheng/netty-go/internal/utils"
)

// Option defines option function
type Option func(options *Options) error

// Options for transport
type Options struct {
	// In server side: listen address.
	// In client side: connect address.
	Address *url.URL

	// Other configure pass by context.WithValue
	Context context.Context

	// Attachment defines the object or data associated with the Channel
	Attachment interface{}
}

// AddressWithoutHost convert host:port to :port
func (lo *Options) AddressWithoutHost() string {
	_, port, err := net.SplitHostPort(lo.Address.Host)
	utils.Assert(err)
	return net.JoinHostPort("", port)
}

// Apply options
func (lo *Options) Apply(options ...Option) error {
	for _, option := range options {
		if option == nil || lo.Context == nil {
			return errors.New("missing transport option or context")
		}
		if err := option(lo); nil != err {
			return err
		}
	}
	return nil
}

// ParseOptions parse options
func ParseOptions(ctx context.Context, url string, options ...Option) (*Options, error) {
	option := &Options{Context: ctx}
	return option, option.Apply(append([]Option{withAddress(url)}, options...)...)
}

// withAddress for server listener or client dialer
func withAddress(address string) Option {
	return func(options *Options) (err error) {
		// A bare hostname such as localhost:8080 otherwise parses as an
		// opaque URL whose scheme is "localhost".
		if !strings.Contains(strings.SplitN(address, "?", 2)[0], "://") && !strings.HasPrefix(address, "/") && strings.Contains(address, ":") {
			address = "//" + address
		}
		options.Address, err = url.Parse(address)
		if err == nil && options.Address.Host == "" {
			return errors.New("missing transport host or port")
		}
		// default path: /
		if options.Address != nil && "" == options.Address.Path {
			options.Address.Path = "/"
		}
		return err
	}
}

// WithContext to hold other configure pass by context.WithValue
func WithContext(ctx context.Context) Option {
	return func(options *Options) error {
		if ctx == nil {
			return errors.New("missing transport context")
		}
		options.Context = ctx
		return nil
	}
}

// WithAttachment a data associated with the Channel
func WithAttachment(attachment interface{}) Option {
	return func(options *Options) error {
		options.Attachment = attachment
		return nil
	}
}
