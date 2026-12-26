package quic

import (
	"context"
	"crypto/tls"
	"errors"

	"github.com/hangtiancheng/netty-go/transport"
	"github.com/quic-go/quic-go"
)

// DefaultOptions default quic options
var DefaultOptions = &Options{}

// Options to define the quic
type Options struct {
	CertFile        string       `json:"certFile"`
	KeyFile         string       `json:"keyFile"`
	ReadBufferSize  int          `json:"readBufferSize"`
	WriteBufferSize int          `json:"writeBufferSize"`
	Config          *quic.Config `json:"-"`
	TLS             *tls.Config  `json:"-"`
}

func (o *Options) Apply() *Options {
	config, err := o.apply()
	if err != nil {
		panic(err)
	}
	return config
}

func (o *Options) apply() (*Options, error) {
	if nil == o.TLS {
		o.TLS = &tls.Config{}
	}

	if "" != o.CertFile || "" != o.KeyFile {
		if cer, err := tls.LoadX509KeyPair(o.CertFile, o.KeyFile); nil != err {
			return nil, err
		} else {
			o.TLS.Certificates = []tls.Certificate{cer}
		}
	}

	return o, nil
}

type contextKey struct{}

// WithOptions to wrap the quic options
func WithOptions(option *Options) transport.Option {
	return func(options *transport.Options) error {
		if option == nil {
			return errors.New("nil quic options")
		}
		config := *option
		if config.TLS != nil {
			config.TLS = config.TLS.Clone()
		}
		applied, err := config.apply()
		if err != nil {
			return err
		}
		options.Context = context.WithValue(options.Context, contextKey{}, applied)
		return nil
	}
}

// FromContext to unwrap the quic options
func FromContext(ctx context.Context, def *Options) *Options {
	if v, ok := ctx.Value(contextKey{}).(*Options); ok {
		return v
	}
	return def
}
