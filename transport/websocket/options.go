package websocket

import (
	"compress/flate"
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"slices"

	"github.com/gorilla/websocket"
	"github.com/hangtiancheng/netty-go/transport"
)

// DefaultOptions default websocket options.
var DefaultOptions = (&Options{
	OpCode:            websocket.TextMessage,
	Dialer:            *websocket.DefaultDialer,
	ServeMux:          http.DefaultServeMux,
	Backlog:           128,
	NoDelay:           true,
	CompressLevel:     flate.BestSpeed,
	CompressThreshold: 512,
}).Apply()

// Options defines the websocket transport configuration.
type Options struct {
	CertFile          string             `json:"certFile"`
	KeyFile           string             `json:"keyFile"`
	OpCode            int                `json:"opCode"`            // TextMessage, BinaryMessage, or their bitwise OR.
	MirrorMessageType bool               `json:"mirrorMessageType"` // For synchronous echoes, use the most recently received opcode.
	Routers           []string           `json:"routers"`
	CheckUTF8         bool               `json:"checkUTF8"`
	MaxFrameSize      int64              `json:"maxFrameSize"` // Maximum incoming message size, including all fragments.
	ReadBufferSize    int                `json:"readBufferSize"`
	WriteBufferSize   int                `json:"writeBufferSize"`
	Backlog           int                `json:"backlog"`
	NoDelay           bool               `json:"nodelay"`
	CompressEnabled   bool               `json:"compressEnabled"`
	CompressLevel     int                `json:"compressLevel"`
	CompressThreshold int64              `json:"compressThreshold"`
	TLS               *tls.Config        `json:"-"`
	Dialer            websocket.Dialer   `json:"-"`
	Upgrader          websocket.Upgrader `json:"-"`
	RequestHeader     http.Header        `json:"-"`
	ResponseHeader    http.Header        `json:"-"`
	ServeMux          *http.ServeMux     `json:"-"`
}

// Apply returns a configured copy so options can be reused by concurrent dials.
func (o *Options) Apply() *Options {
	config, err := o.apply()
	if err != nil {
		panic(err)
	}
	return config
}

func (o *Options) apply() (*Options, error) {
	options := *o
	o = &options
	o.RequestHeader = o.RequestHeader.Clone()
	o.ResponseHeader = o.ResponseHeader.Clone()
	if o.OpCode == 0 {
		o.OpCode = websocket.TextMessage
	}
	if o.OpCode & ^(websocket.TextMessage|websocket.BinaryMessage) != 0 || o.MaxFrameSize < 0 || o.Backlog < 0 || o.CompressThreshold < 0 {
		return nil, errors.New("invalid WebSocket limits or opcode")
	}
	if o.CompressEnabled && (o.CompressLevel < flate.HuffmanOnly || o.CompressLevel > flate.BestCompression) {
		return nil, errors.New("invalid compression level")
	}
	o.Routers = slices.Clone(o.Routers)
	o.Dialer.Subprotocols = slices.Clone(o.Dialer.Subprotocols)
	o.Upgrader.Subprotocols = slices.Clone(o.Upgrader.Subprotocols)
	if o.ServeMux == nil {
		o.ServeMux = http.DefaultServeMux
	}
	if o.ReadBufferSize > 0 {
		o.Dialer.ReadBufferSize = o.ReadBufferSize
		o.Upgrader.ReadBufferSize = o.ReadBufferSize
	}
	if o.WriteBufferSize > 0 {
		o.Dialer.WriteBufferSize = o.WriteBufferSize
		o.Upgrader.WriteBufferSize = o.WriteBufferSize
	}
	o.Dialer.EnableCompression = o.CompressEnabled
	o.Upgrader.EnableCompression = o.CompressEnabled
	if o.TLS != nil {
		o.TLS = o.TLS.Clone()
	}
	if o.CertFile != "" || o.KeyFile != "" {
		cert, err := tls.LoadX509KeyPair(o.CertFile, o.KeyFile)
		if err != nil {
			return nil, err
		}
		if o.TLS == nil {
			o.TLS = &tls.Config{}
		}
		o.TLS.Certificates = append(slices.Clip(o.TLS.Certificates), cert)
	}
	if o.TLS != nil {
		o.Dialer.TLSClientConfig = o.TLS
	}
	return o, nil
}

type contextKey struct{}

// WithOptions wraps the websocket options.
func WithOptions(option *Options) transport.Option {
	return func(options *transport.Options) error {
		if option == nil {
			return errors.New("nil websocket options")
		}
		applied, err := option.apply()
		if err != nil {
			return err
		}
		options.Context = context.WithValue(options.Context, contextKey{}, applied)
		return nil
	}
}

// FromContext unwraps the websocket options.
func FromContext(ctx context.Context, def *Options) *Options {
	if v, ok := ctx.Value(contextKey{}).(*Options); ok {
		return v
	}
	return def
}
