package netty

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	bufferpool "github.com/libp2p/go-buffer-pool"

	"github.com/hangtiancheng/netty-go/internal/utils"
	"github.com/hangtiancheng/netty-go/transport"
)

// ErrAsyncNoSpace indicates that a nonblocking write queue is full.
var ErrAsyncNoSpace = errors.New("async write queue is full")

// Channel owns one connection, its pipeline and its lifetime context.
type Channel interface {
	// ID channel id
	ID() int64

	// Write a message through the Pipeline
	Write(Message) error

	// Trigger user event
	Trigger(event Event)

	// Close through the Pipeline
	Close(err error)

	// IsActive return true if the Channel is active and so connected
	IsActive() bool

	// Writev sends raw buffers without invoking outbound handlers.
	Writev([][]byte) (int64, error)

	// Write1 sends a raw buffer without invoking outbound handlers.
	Write1(p []byte) (n int, err error)

	// CtxWrite1 channels with asynchronous write enabled, writes will block until the write is successfully sent to the queue or times out.
	// for synchronous write channels, SetWriteDeadline will be called to ensure that the blocking write operation is interrupted after a timeout.
	CtxWrite1(ctx context.Context, p []byte) (n int, err error)

	// CtxWritev channels with asynchronous write enabled, writes will block until the write is successfully sent to the queue or times out.
	// for synchronous write channels, SetWriteDeadline will be called to ensure that the blocking write operation is interrupted after a timeout.
	CtxWritev(ctx context.Context, pv [][]byte) (n int64, err error)

	// ReadFrom reads data from r until EOF or error.
	// The return value n counts bytes written or accepted by the queue.
	ReadFrom(r io.Reader) (n int64, err error)

	// Writer return the channel writer.
	Writer() io.Writer

	// LocalAddr local address
	LocalAddr() string

	// RemoteAddr remote address
	RemoteAddr() string

	// Transport get transport of channel
	Transport() transport.Transport

	// Pipeline get pipeline of channel
	Pipeline() Pipeline

	// Attachment get attachment
	Attachment() Attachment

	// SetAttachment set attachment
	SetAttachment(Attachment)

	// Context channel context
	Context() context.Context

	// Start send & write routines.
	serveChannel()
}

// NewChannel returns a synchronous channel factory.
func NewChannel() ChannelFactory {
	return func(id int64, ctx context.Context, pipeline Pipeline, transport transport.Transport, executor Executor) Channel {
		return newChannelWith(ctx, pipeline, transport, executor, id, 0, false)
	}
}

const defaultDrainTimeout = 30 * time.Second

// NewAsyncWriteChannel waits up to 30 seconds between completed write
// batches when closing normally. An error close has a one-second grace period.
func NewAsyncWriteChannel(writeQueueSize int, untilWrite bool) ChannelFactory {
	return NewAsyncWriteChannelWithDrainTimeout(writeQueueSize, untilWrite, defaultDrainTimeout)
}

// NewAsyncWriteChannelWithDrainTimeout configures the idle limit for draining
// accepted writes on Close(nil). Zero waits until completion or cancellation.
// A single Writev or Flush must finish within the limit.
func NewAsyncWriteChannelWithDrainTimeout(writeQueueSize int, untilWrite bool, timeout time.Duration) ChannelFactory {
	utils.AssertIf(timeout < 0, "negative drain timeout")
	return func(id int64, ctx context.Context, pipeline Pipeline, tr transport.Transport, executor Executor) Channel {
		c := newChannelWith(ctx, pipeline, tr, executor, id, writeQueueSize, untilWrite).(*channel)
		c.drainTimeout = timeout
		return c
	}
}

// newChannelWith internal method for NewChannel & NewBufferedChannel
func newChannelWith(ctx context.Context, pipeline Pipeline, transport transport.Transport, executor Executor, id int64, writeQueueSize int, untilWrite bool) Channel {
	childCtx, cancel := context.WithCancel(ctx)

	var (
		writeQueue     chan []byte
		writeLock      chan struct{}
		writeBuffers   net.Buffers
		recycleBuffers net.Buffers
	)

	// enable async write
	if writeQueueSize > 0 {
		writeQueue = make(chan []byte, writeQueueSize)
		writeBuffers = make(net.Buffers, 0, writeQueueSize/2+1)
		recycleBuffers = make(net.Buffers, 0, writeQueueSize/2+1)
	} else {
		writeLock = make(chan struct{}, 1)
	}

	return &channel{
		id:             id,
		ctx:            childCtx,
		cancel:         cancel,
		pipeline:       pipeline,
		transport:      transport,
		executor:       executor,
		writeQueue:     writeQueue,
		writeLock:      writeLock,
		recycleBuffers: recycleBuffers,
		writeBuffers:   writeBuffers,
		untilWrite:     untilWrite,
		drainTimeout:   defaultDrainTimeout,
	}
}

// implement of Channel
type channel struct {
	id             int64
	ctx            context.Context
	cancel         context.CancelFunc
	transport      transport.Transport
	executor       Executor
	pipeline       Pipeline
	attachmentMu   sync.RWMutex
	attachment     Attachment
	writeQueue     chan []byte
	recycleBuffers net.Buffers
	writeBuffers   net.Buffers
	untilWrite     bool
	writeLock      chan struct{} // serializes synchronous writes, including deadline changes

	// mu serializes queue admission, writer startup/exit and the first Close.
	mu              sync.Mutex
	closeErr        error // non-nil once closing, even for Close(nil)
	writerDone      chan struct{}
	writerErr       error
	drainTimeout    time.Duration
	drainProgress   chan struct{}
	space           chan struct{} // created only when a producer needs to wait
	activating      bool
	pendingInactive func()
}

// ID get channel id
func (c *channel) ID() int64 {
	return c.id
}

// Write a message through the Pipeline
func (c *channel) Write(message Message) error {
	if err := c.writeError(); err != nil {
		return err
	}
	return c.invokeMethod(func() {
		c.pipeline.FireChannelWrite(message)
	})
}

func (c *channel) writeError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closeErr != nil {
		return c.closeErr
	}
	return c.ctx.Err()
}

// Trigger trigger event
func (c *channel) Trigger(event Event) {
	c.invokeMethod(func() {
		c.pipeline.FireChannelEvent(event)
	})
}

// Close through the Pipeline
func (c *channel) Close(err error) {
	c.close(err, false)
}

func (c *channel) close(err error, writerFailed bool) {
	c.mu.Lock()
	if writerFailed {
		c.writerErr = err
		c.discardQueue()
		close(c.writerDone)
		c.writerDone = nil
	}
	if c.closeErr != nil {
		c.mu.Unlock()
		return
	}
	c.closeErr = err
	if err == nil {
		c.closeErr = net.ErrClosed
	}
	c.notifySpace()
	done := c.writerDone
	if done != nil && err == nil {
		c.drainProgress = make(chan struct{}, 1)
	}
	c.mu.Unlock()

	if done != nil {
		if drainErr := c.drain(done, err == nil); drainErr != nil {
			c.mu.Lock()
			c.discardQueue()
			if err == nil {
				err = drainErr
				c.closeErr = err
			}
			c.mu.Unlock()
		}
	}
	_ = c.transport.Close()
	c.cancel()
	// Close must interrupt I/O immediately, including a write in HandleActive.
	// Deliver the notification only once activation has unwound. Waiting here
	// would deadlock if the active handler itself called Close.
	notify := func() { c.invokeMethod(func() { c.pipeline.FireChannelInactive(err) }) }
	c.mu.Lock()
	if c.activating {
		c.pendingInactive = notify
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	notify()
}

func (c *channel) drain(done <-chan struct{}, graceful bool) error {
	timeout := c.drainTimeout
	canceled := c.ctx.Done()
	if !graceful {
		timeout = time.Second
		canceled = nil
	}
	var timer *time.Timer
	var expired <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		expired = timer.C
	}
	for {
		select {
		case <-done:
			return c.writerErr
		case <-canceled:
			return context.Cause(c.ctx)
		case <-expired:
			return context.DeadlineExceeded
		case <-c.drainProgress:
			if timer != nil {
				timer.Reset(timeout)
			}
		}
	}
}

// Caller holds mu. In-flight buffers belong to writeBatch.
func (c *channel) discardQueue() {
	for len(c.writeQueue) > 0 {
		bufferpool.Put(<-c.writeQueue)
	}
}

func (c *channel) notifySpace() {
	if c.space != nil {
		close(c.space)
		c.space = nil
	}
}

// Writev sends raw buffers without invoking outbound handlers.
func (c *channel) Writev(p [][]byte) (int64, error) {
	return c.CtxWritev(context.Background(), p)
}

// Write1 sends a raw buffer without invoking outbound handlers.
func (c *channel) Write1(p []byte) (n int, err error) {
	return c.CtxWrite1(context.Background(), p)
}

// CtxWrite1 writes a single buffer or queues a private copy.
func (c *channel) CtxWrite1(ctx context.Context, p []byte) (int, error) {
	return c.write1(ctx, p, true)
}

func (c *channel) write1(ctx context.Context, p []byte, clone bool) (int, error) {
	if c.writeQueue != nil {
		n, err := c.asyncWrite(ctx, p, clone)
		return int(n), err
	}
	n, err := c.syncWrite(ctx, int64(len(p)), func() (int64, error) {
		n, err := c.transport.Write(p)
		return int64(n), err
	})
	return int(n), err
}

// CtxWritev writes a vector or queues a private copy.
func (c *channel) CtxWritev(ctx context.Context, pv [][]byte) (int64, error) {
	if c.writeQueue != nil {
		return c.asyncWritev(ctx, pv)
	}
	// net.Buffers.WriteTo consumes the slice headers. Only the transport's
	// private copy may be advanced, even on partial failure.
	return c.syncWrite(ctx, utils.CountOf(pv), func() (int64, error) { return c.transport.Writev(slices.Clone(pv)) })
}

func (c *channel) syncWrite(ctx context.Context, expected int64, write func() (int64, error)) (int64, error) {
	if err := c.writeError(); err != nil {
		return 0, err
	}
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-c.ctx.Done():
		return 0, c.writeError()
	case c.writeLock <- struct{}{}:
	}
	defer func() { <-c.writeLock }()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := c.writeError(); err != nil {
		return 0, err
	}

	deadline, hasDeadline := ctx.Deadline()
	if hasDeadline {
		if err := c.transport.SetWriteDeadline(deadline); err != nil {
			return 0, err
		}
	}
	if ctx.Done() != nil {
		interrupted := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			defer close(interrupted)
			_ = c.transport.SetWriteDeadline(time.Now())
		})
		defer func() {
			// A pending callback must finish before another writer starts.
			if !stop() {
				<-interrupted
			} else if !hasDeadline {
				return
			}
			_ = c.transport.SetWriteDeadline(time.Time{})
		}()
	}
	n, err := write()
	if err == nil && n != expected {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = c.transport.Flush()
	}
	if err != nil && ctx.Err() != nil {
		return n, ctx.Err()
	}
	return n, err
}

// ReadFrom reads data from r until EOF or error.
// The return value n counts bytes written or accepted by the queue.
func (c *channel) ReadFrom(r io.Reader) (n int64, err error) {
	if err := c.writeError(); err != nil {
		return 0, err
	}

	const MinRead = 1024
	empty := 0

	for {
		dataBuff := bufferpool.Get(MinRead)

		rn, rerr := r.Read(dataBuff)
		if rn < 0 || rn > len(dataBuff) {
			bufferpool.Put(dataBuff)
			panic("reader returned invalid count from Read")
		}
		if rn > 0 {
			empty = 0
			wn, werr := c.write1(context.Background(), dataBuff[:rn], false)
			n += int64(wn)
			// Async writes own the buffer only after a successful enqueue.
			if c.writeQueue == nil || werr != nil {
				bufferpool.Put(dataBuff)
			}
			if nil != werr {
				return n, werr
			}
			if wn != rn {
				return n, io.ErrShortWrite
			}
		} else {
			bufferpool.Put(dataBuff)
			empty++
			if empty >= 100 && rerr == nil {
				return n, io.ErrNoProgress
			}
		}

		if rerr != nil {
			if rerr == io.EOF {
				return n, nil
			}
			return n, rerr
		}
	}
}

func (c *channel) Writer() io.Writer {
	return channelWriter{c}
}

func (c *channel) asyncWrite(ctx context.Context, p []byte, clone bool) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if clone {
		buf := bufferpool.Get(len(p))
		copy(buf, p)
		p = buf
	}
	if err := c.enqueue(ctx, p); err != nil {
		if clone {
			bufferpool.Put(p)
		}
		return 0, err
	}
	return int64(len(p)), nil
}

func (c *channel) enqueue(ctx context.Context, p []byte) error {
	for {
		c.mu.Lock()
		err := c.closeErr
		if err == nil {
			err = c.ctx.Err()
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			c.mu.Unlock()
			return err
		}
		if len(c.writeQueue) < cap(c.writeQueue) {
			c.writeQueue <- p
			start := c.writerDone == nil
			if start {
				c.writerDone = make(chan struct{})
			}
			c.mu.Unlock()
			if start {
				c.executor.Exec(c.writeOnce)
			}
			return nil
		}
		if !c.untilWrite {
			c.mu.Unlock()
			return ErrAsyncNoSpace
		}
		if c.space == nil {
			c.space = make(chan struct{})
		}
		space := c.space
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.ctx.Done():
			return c.writeError()
		case <-space:
		}
	}
}

func (c *channel) asyncWritev(ctx context.Context, p [][]byte) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	dataLen := utils.CountOf(p)
	if int64(int(dataLen)) != dataLen || int(dataLen) < 0 {
		return 0, io.ErrShortBuffer
	}

	dataBuff := bufferpool.Get(int(dataLen))
	offset := 0
	for _, b := range p {
		offset += copy(dataBuff[offset:], b)
	}

	n, err := c.asyncWrite(ctx, dataBuff, false)
	if err != nil {
		bufferpool.Put(dataBuff)
	}
	return n, err
}

// IsActive return true if the Channel is active and so connected
func (c *channel) IsActive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeErr == nil && c.ctx.Err() == nil
}

// Transport get transport of channel
func (c *channel) Transport() transport.Transport {
	return c.transport
}

// Pipeline get pipeline of channel
func (c *channel) Pipeline() Pipeline {
	return c.pipeline
}

// LocalAddr get local address of channel
func (c *channel) LocalAddr() string {
	return c.transport.LocalAddr().String()
}

// RemoteAddr get remote address of channel
func (c *channel) RemoteAddr() string {
	return c.transport.RemoteAddr().String()
}

// Attachment get attachment of channel
func (c *channel) Attachment() Attachment {
	c.attachmentMu.RLock()
	defer c.attachmentMu.RUnlock()
	return c.attachment
}

// SetAttachment set attachment of channel
func (c *channel) SetAttachment(v Attachment) {
	c.attachmentMu.Lock()
	defer c.attachmentMu.Unlock()
	c.attachment = v
}

// Context get context of channel
func (c *channel) Context() context.Context {
	return c.ctx
}

// serveChannel start write & read routines
func (c *channel) serveChannel() {
	signal := make(chan struct{})
	defer func() { <-signal }()

	c.executor.Exec(func() {
		c.readLoop(func() {
			close(signal)
		})
	})
}

func (c *channel) invokeMethod(fn func()) (failure error) {

	defer func() {
		if err := recover(); nil != err {
			failure = AsException(err)
			if !c.IsActive() {
				return
			}
			c.pipeline.FireChannelException(failure)

			if e, ok := err.(error); ok {
				var ne net.Error
				if errors.As(e, &ne) && !ne.Timeout() {
					c.Close(e)
				}
			}
		}
	}()

	fn()
	return nil
}

func (c *channel) activate() {
	c.mu.Lock()
	if c.closeErr != nil || c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	c.activating = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.activating = false
		notify := c.pendingInactive
		c.pendingInactive = nil
		c.mu.Unlock()
		if notify != nil {
			notify()
		}
	}()
	c.invokeMethod(c.pipeline.FireChannelActive)
}

// Only a terminal read from the underlying stream should force a close
// after an exception handler consumes an EOF from a decoder.
type inboundTransport struct {
	transport.Transport
	terminal atomic.Pointer[error]
}

func (r *inboundTransport) Read(p []byte) (int, error) {
	n, err := r.Transport.Read(p)
	if err != nil && terminalRead(r.Transport, err) {
		failure := err
		r.terminal.Store(&failure)
	}
	return n, err
}

func terminalRead(tr transport.Transport, err error) bool {
	if policy, ok := tr.(transport.ReadErrorPolicy); ok {
		return policy.TerminalReadError(err)
	}
	var ne net.Error
	return !errors.As(err, &ne) || !ne.Timeout()
}

// EndPacket marks a consumed message boundary. Any subsequent EOF from
// decoding the packet belongs to the buffered message, not the connection.
func (r *inboundTransport) EndPacket() { r.terminal.Store(nil) }

// readLoop reading message of channel
func (c *channel) readLoop(done func()) {

	defer func() {
		c.Close(AsException(recover()))
	}()

	// Activation can itself block on I/O, e.g. while sending a greeting.
	stop := context.AfterFunc(c.ctx, func() { c.Close(context.Cause(c.ctx)) })
	defer stop()
	func() {
		defer done()
		c.activate()
	}()

	c.waitForInbound()
	input := &inboundTransport{Transport: c.transport}
	for {
		select {
		case <-c.ctx.Done():
			c.Close(context.Cause(c.ctx))
			return
		default:
			input.terminal.Store(nil)
			err := c.invokeMethod(func() {
				c.pipeline.FireChannelRead(input)
			})
			// An exception handler may log and consume an EOF. Retrying it
			// on a closed stream would otherwise spin indefinitely.
			if terminal := input.terminal.Load(); terminal != nil {
				if err == nil {
					err = *terminal
				}
				c.Close(err)
				return
			}
		}
	}
}

func (c *channel) waitForInbound() {
	if p, ok := c.pipeline.(interface{ WaitForInbound(<-chan struct{}) }); ok {
		p.WaitForInbound(c.ctx.Done())
		return
	}
	// A third-party pipeline may only implement the original Pipeline API.
	// Recheck while idle, without spinning or polling once reading starts.
	for c.pipeline.IndexOf(func(h Handler) bool { _, ok := h.(InboundHandler); return ok }) < 0 {
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// writeOnce sending messages of channel
func (c *channel) writeOnce() {
	defer func() {
		if err := recover(); err != nil {
			c.close(AsException(err), true)
		}
	}()
	for {
		c.mu.Lock()
		send := c.writeBuffers[:0]
		recycle := c.recycleBuffers[:0]
		for len(send) < cap(send) && len(c.writeQueue) > 0 {
			pkt := <-c.writeQueue
			send = append(send, pkt)
			recycle = append(recycle, pkt)
		}
		c.notifySpace()
		c.mu.Unlock()

		if len(send) > 0 {
			c.writeBatch(send, recycle)
			c.mu.Lock()
			select {
			case c.drainProgress <- struct{}{}:
			default:
			}
			c.mu.Unlock()
			if len(c.writeQueue) > 0 {
				continue
			}
		}
		utils.Assert(c.transport.Flush())

		c.mu.Lock()
		if len(c.writeQueue) == 0 {
			close(c.writerDone)
			c.writerDone = nil
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
	}
}

// writeBatch keeps the original slices alive until Writev has finished, even
// when the transport consumes the slice headers or fails partway through.
func (c *channel) writeBatch(sendBuffers, recycleBuffers net.Buffers) {
	defer func() {
		for index, buf := range recycleBuffers {
			bufferpool.Put(buf)
			sendBuffers[index] = nil
			recycleBuffers[index] = nil
		}
	}()
	expected := utils.CountOf(sendBuffers)
	if n := utils.AssertLong(c.transport.Writev(sendBuffers)); n != expected {
		panic(io.ErrShortWrite)
	}
}

type channelWriter struct {
	channel Channel
}

func (c channelWriter) Write(p []byte) (n int, err error) {
	return c.channel.Write1(p)
}
