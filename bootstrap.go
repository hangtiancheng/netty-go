package netty

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/hangtiancheng/netty-go/transport"
	"github.com/hangtiancheng/netty-go/transport/tcp"
)

// ErrServerClosed signals listener shutdown or a closed bootstrap.
var ErrServerClosed = errors.New("netty: Server closed")

// Bootstrap makes it easy to bootstrap a channel
type Bootstrap interface {
	// Context return context
	Context() context.Context
	// Listen create a listener
	Listen(url string, option ...transport.Option) Listener
	// Connect to remote endpoint
	Connect(url string, option ...transport.Option) (Channel, error)
	// Shutdown stops listeners and channels.
	Shutdown()
}

// NewBootstrap creates a TCP bootstrap and applies the supplied options.
func NewBootstrap(option ...Option) Bootstrap {

	opts := &bootstrapOptions{
		channelIDFactory: SequenceID(),
		pipelineFactory:  NewPipeline,
		channelFactory:   NewAsyncWriteChannel(64, true),
		transportFactory: tcp.New(),
		executor:         AsyncExecutor(),
		holder:           NewChannelHolder(128),
	}
	opts.bootstrapCtx, opts.bootstrapCancel = context.WithCancelCause(context.Background())

	for i := range option {
		option[i](opts)
	}

	return &bootstrap{bootstrapOptions: opts}
}

// bootstrap implement
type bootstrap struct {
	*bootstrapOptions
	listeners sync.Map // url - Listener
}

// Context to get context
func (bs *bootstrap) Context() context.Context {
	return bs.bootstrapCtx
}

// transport.WithContext can supply an independent cancellation tree.
// Keep its values and deadlines while still honoring bootstrap shutdown.
func (bs *bootstrap) linkContext(ctx context.Context) (context.Context, func()) {
	if ctx.Done() == bs.Context().Done() {
		return ctx, nil
	}
	linked, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(bs.Context(), func() { cancel(context.Cause(bs.Context())) })
	return linked, func() {
		stop()
		cancel(nil)
	}
}

// ServeChannel to serve channel
func (bs *bootstrap) ServeChannel(ctx context.Context, transport transport.Transport, attachment Attachment, childChannel bool) Channel {

	ctx, release := bs.linkContext(ctx)
	return bs.serveChannel(ctx, transport, attachment, childChannel, release)
}

func (bs *bootstrap) serveChannel(ctx context.Context, tr transport.Transport, attachment Attachment, childChannel bool, release func()) Channel {
	// create a new pipeline
	pl := bs.pipelineFactory()

	// generate a channel id
	cid := bs.channelIDFactory()

	// create a channel
	ch := bs.channelFactory(cid, ctx, pl, tr, bs.executor)
	if release != nil {
		context.AfterFunc(ch.Context(), release)
	}

	// set the attachment if necessary
	if nil != attachment {
		ch.SetAttachment(attachment)
	}

	// initialization pipeline
	init := bs.clientInitializer
	if childChannel {
		init = bs.childInitializer
	}
	if init != nil {
		init(ch)
	}

	// add a first handler for connection managed.
	if nil != bs.holder {
		pl.AddFirst(bs.holder)
	}

	// serve channel.
	ch.Pipeline().ServeChannel(ch)
	return ch
}

// Connect to the remote server with options
func (bs *bootstrap) Connect(url string, option ...transport.Option) (Channel, error) {

	options, err := transport.ParseOptions(bs.Context(), url, option...)
	if nil != err {
		return nil, err
	}

	if bs.Context().Err() != nil {
		return nil, ErrServerClosed
	}
	if err := options.Context.Err(); err != nil {
		return nil, err
	}
	var release func()
	options.Context, release = bs.linkContext(options.Context)
	defer func() {
		if release != nil {
			release()
		}
	}()
	// connect to remote endpoint
	t, err := bs.transportFactory.Connect(options)
	if nil != err {
		return nil, err
	}

	if bs.Context().Err() != nil {
		_ = t.Close()
		return nil, ErrServerClosed
	}
	if err := options.Context.Err(); err != nil {
		_ = t.Close()
		return nil, err
	}
	// serve client transport
	ch := bs.serveChannel(options.Context, t, options.Attachment, false, release)
	release = nil // the channel now owns the cancellation hook
	return ch, nil
}

// Listen to the address with options
func (bs *bootstrap) Listen(url string, option ...transport.Option) Listener {
	l := &listener{bs: bs, url: url, option: option}
	if _, loaded := bs.listeners.LoadOrStore(url, l); loaded {
		l.registrationErr = fmt.Errorf("duplicate listener: %s", url)
	}
	return l
}

// Shutdown the bootstrap
func (bs *bootstrap) Shutdown() {
	// all channels will be canceled.
	bs.bootstrapCancel(ErrServerClosed)

	// close all listener
	bs.listeners.Range(func(key, value any) bool {
		_ = value.(Listener).Close()
		return true
	})

	// close all channels
	if nil != bs.holder {
		bs.holder.CloseAll(ErrServerClosed)
	}
}

// Listener binds one address and dispatches accepted channels.
type Listener interface {
	// Addr returns the bound address after Acquire, or nil before binding.
	Addr() net.Addr
	// Acquire binds the configured address. Repeated calls are idempotent.
	Acquire() error
	// Close the listener
	Close() error
	// Sync acquires, accepts and closes the listener before returning.
	Sync() error
	// Async runs Sync on the configured executor and reports its result.
	Async(func(error))
}

// impl Listener
type listener struct {
	bs              *bootstrap
	url             string
	option          []transport.Option
	options         *transport.Options
	acceptor        transport.Acceptor
	mu              sync.Mutex
	closed          bool
	registrationErr error
	stop            func()
}

func (l *listener) Addr() net.Addr {
	if a := l.Acceptor(); a != nil {
		return a.Addr()
	}
	return nil
}

// Acceptor returned the acceptor
func (l *listener) Acceptor() transport.Acceptor {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.acceptor
}

// Acquire binds the configured address. Repeated calls are idempotent.
func (l *listener) Acquire() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.bs.Context().Err() != nil {
		return ErrServerClosed
	}
	if l.registrationErr != nil {
		return l.registrationErr
	}
	if l.acceptor != nil {
		return nil
	}
	opts, err := transport.ParseOptions(l.bs.Context(), l.url, l.option...)
	if err != nil {
		return err
	}
	if opts.Context.Err() != nil {
		return ErrServerClosed
	}
	// Closing a listener must not cancel channels already accepted by it.
	listenOpts := *opts
	var release func()
	listenOpts.Context, release = l.bs.linkContext(opts.Context)
	a, err := l.bs.transportFactory.Listen(&listenOpts)
	if err != nil {
		if release != nil {
			release()
		}
		return err
	}
	l.options, l.acceptor = opts, a
	stop := context.AfterFunc(listenOpts.Context, func() { _ = l.Close() })
	l.stop = func() {
		stop()
		if release != nil {
			release()
		}
	}
	return nil
}

// Close listener
func (l *listener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	defer l.bs.listeners.CompareAndDelete(l.url, l)
	if l.stop != nil {
		l.stop()
	}
	if l.acceptor != nil {
		return l.acceptor.Close()
	}
	return nil
}

// Sync accept new transport from listener
func (l *listener) Sync() error {
	defer l.Close()
	if err := l.Acquire(); err != nil {
		return err
	}
	// Acquire publishes immutable options and acceptor. Never hold mu in Accept.
	for {
		t, err := l.acceptor.Accept()
		l.mu.Lock()
		closed := l.closed || l.options.Context.Err() != nil || l.bs.Context().Err() != nil
		l.mu.Unlock()
		if closed {
			if t != nil {
				_ = t.Close()
			}
			return ErrServerClosed
		}
		if err != nil {
			return err
		}
		l.bs.ServeChannel(l.options.Context, t, l.options.Attachment, true)
	}
}

// Async accept new transport from listener
func (l *listener) Async(fn func(err error)) {
	l.bs.executor.Exec(func() {
		err := l.Sync()
		if fn != nil {
			fn(err)
		}
	})
}
