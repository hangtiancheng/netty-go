package netty

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hangtiancheng/netty-go/transport"
)

func TestChannelRejectsClosedAndCanceledWrites(t *testing.T) {
	for _, size := range []int{0, 4} {
		c, tr, exec := newPoolTestChannel(t.Context(), size, true)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		data := []byte("hello")
		if _, err := c.CtxWrite1(ctx, data); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled write: %v", err)
		}
		if _, err := c.CtxWritev(ctx, [][]byte{data}); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled vector write: %v", err)
		}
		exec.run()
		c.Close(nil)
		if err := c.Write(data); !errors.Is(err, net.ErrClosed) {
			t.Errorf("pipeline write after Close(nil): %v", err)
		}
		if _, err := c.Write1(data); !errors.Is(err, net.ErrClosed) {
			t.Errorf("write after Close(nil): %v", err)
		}
		if _, err := c.CtxWritev(t.Context(), [][]byte{data}); !errors.Is(err, net.ErrClosed) {
			t.Errorf("vector write after Close(nil): %v", err)
		}
		exec.run()
		if tr.data.Len() != 0 {
			t.Errorf("rejected writes reached transport: %q", tr.data.String())
		}
	}
}

func TestChannelWriteFailureReturned(t *testing.T) {
	c, tr, _ := newPoolTestChannel(t.Context(), 0, false)
	defer c.Close(nil)
	c.pipeline.(*pipeline).channel = c
	tr.writeErr = io.ErrClosedPipe
	var seen error
	c.pipeline.AddLast(ExceptionHandlerFunc(func(_ ExceptionContext, ex Exception) { seen = ex }))
	if err := c.Write([]byte("test")); !errors.Is(err, tr.writeErr) || !errors.Is(seen, tr.writeErr) {
		t.Fatalf("returned %v, handler saw %v", err, seen)
	}
}

func TestAsyncCloseUnblocksWriters(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	c := newChannelWith(t.Context(), NewPipeline(), transport.NewTransport(left, 16, 16), AsyncExecutor(), 1, 1, true).(*channel)
	if _, err := c.Write1(make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write1([]byte("queued")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := c.Write1([]byte("pending")); !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("write: %v", err)
			}
		})
	}
	wg.Go(func() { c.Close(io.ErrClosedPipe) })
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = right.Close()
		wg.Wait()
		t.Fatal("Close blocked on peer that never reads")
	}
}

func TestChannelParentCancelInterruptsRead(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pl := NewPipeline()
	started, done := make(chan struct{}), make(chan struct{})
	pl.AddLast(InboundHandlerFunc(func(_ InboundContext, m Message) {
		close(started)
		_, _ = m.(io.Reader).Read(make([]byte, 1))
	}), InactiveHandlerFunc(func(_ InactiveContext, _ Exception) { close(done) }))
	c := newChannelWith(ctx, pl, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
	defer c.Close(nil)
	pl.ServeChannel(c)
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("read still blocked after parent cancellation")
	}
}

func TestReadLoopStopsOnHandledEOF(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	right.Close()
	p := NewPipeline()
	calls := 0
	inactive := make(chan struct{})
	p.AddLast(InboundHandlerFunc(func(ctx InboundContext, m Message) {
		_, err := m.(io.Reader).Read(make([]byte, 1))
		panic(err)
	}), ExceptionHandlerFunc(func(ctx ExceptionContext, ex Exception) {
		calls++
		if calls > 1 {
			ctx.Close(ex)
		}
	}), InactiveHandlerFunc(func(InactiveContext, Exception) { close(inactive) }))
	c := newChannelWith(t.Context(), p, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
	p.ServeChannel(c)
	select {
	case <-inactive:
		if calls != 1 {
			t.Fatalf("retried EOF %d times", calls)
		}
	case <-time.After(time.Second):
		t.Fatal("channel still active")
	}
}

func TestChannelCanceledDuringActivation(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := NewPipeline()
	started := make(chan struct{})
	p.AddLast(ActiveHandlerFunc(func(ctx ActiveContext) {
		close(started)
		_, _ = ctx.Channel().Write1([]byte("blocked"))
	}))
	c := newChannelWith(ctx, p, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
	defer c.Close(nil)
	done := make(chan struct{})
	go func() { p.ServeChannel(c); close(done) }()
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancellation did not interrupt activation")
	}
}

func TestLateInboundHandler(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	p := NewPipeline()
	c := newChannelWith(t.Context(), p, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
	defer c.Close(nil)
	p.ServeChannel(c)
	done := make(chan struct{})
	p.AddLast(InboundHandlerFunc(func(ctx InboundContext, m Message) {
		close(done)
		ctx.Close(nil)
	}))
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reader never started")
	}
}

func TestExceptionHandlerPanic(t *testing.T) {
	c, tr, _ := newPoolTestChannel(t.Context(), 0, false)
	defer c.Close(nil)
	c.pipeline.(*pipeline).channel = c
	tr.writeErr = io.ErrClosedPipe
	c.pipeline.AddLast(ExceptionHandlerFunc(func(ExceptionContext, Exception) { panic("secondary failure") }))
	if err := c.Write([]byte("x")); !errors.Is(err, tr.writeErr) || c.IsActive() {
		t.Fatalf("err=%v active=%t", err, c.IsActive())
	}
}

func TestSyncWritevPreservesCallerBuffers(t *testing.T) {
	c, tr, _ := newPoolTestChannel(t.Context(), 0, false)
	defer c.Close(nil)
	parts := [][]byte{[]byte("one"), []byte("two")}
	for range 2 {
		if n, err := c.Writev(parts); err != nil || n != 6 {
			t.Fatalf("Writev %d, %v", n, err)
		}
	}
	if tr.data.String() != "onetwoonetwo" {
		t.Fatalf("sent %q", tr.data.String())
	}
}

type shortTransport struct{ poolTestTransport }

func (*shortTransport) Write(p []byte) (int, error)       { return 1, nil }
func (*shortTransport) Writev(net.Buffers) (int64, error) { return 1, nil }

func TestShortTransportWrites(t *testing.T) {
	for _, size := range []int{0, 2} {
		c, _, executor := newPoolTestChannel(t.Context(), size, false)
		defer c.Close(nil)
		c.transport = &shortTransport{}
		_, err := c.Write1([]byte("abc"))
		if size > 0 {
			executor.run()
			err = c.writeError()
		}
		if !errors.Is(err, io.ErrShortWrite) {
			t.Errorf("queue %d write: %v", size, err)
		}
	}
}

func TestActivationOrdering(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := NewPipeline()
	events := make(chan string, 4)
	entered := make(chan struct{})
	p.AddLast(ActiveHandlerFunc(func(ctx ActiveContext) {
		close(entered)
		_, _ = ctx.Channel().Write1([]byte("blocked"))
		ctx.HandleActive()
		events <- "return"
	}), ActiveHandlerFunc(func(ctx ActiveContext) { events <- "active" }), InactiveHandlerFunc(func(InactiveContext, Exception) { events <- "inactive" }))
	ch := newChannelWith(ctx, p, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
	defer ch.Close(nil)
	done := make(chan struct{})
	go func() { p.ServeChannel(ch); close(done) }()
	<-entered
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked activation")
	}
	for _, want := range []string{"return", "inactive"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing %q", want)
		}
	}
}

type wrappedPipeline struct{ Pipeline }

func TestWrappedPipelineLateReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := net.Pipe()
		defer right.Close()
		p := &wrappedPipeline{NewPipeline()}
		c := newChannelWith(t.Context(), p, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
		defer c.Close(nil)
		p.ServeChannel(c)
		synctest.Wait()
		done := make(chan struct{})
		p.AddLast(InboundHandlerFunc(func(ctx InboundContext, m Message) { close(done); ctx.Close(nil) }))
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("late handler ignored")
		}
	})
}

func TestGracefulDrainSlowReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := net.Pipe()
		defer right.Close()
		c := newChannelWith(t.Context(), NewPipeline(), transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 64, true)
		for range 10 {
			if _, err := c.Write1([]byte("x")); err != nil {
				t.Fatal(err)
			}
		}
		go c.Close(nil)
		for i := range 10 {
			time.Sleep(250 * time.Millisecond)
			if _, err := io.ReadFull(right, make([]byte, 1)); err != nil {
				t.Fatalf("read %d: %v", i, err)
			}
		}
	})
}

func TestDrainProgressAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := net.Pipe()
		defer right.Close()
		p := NewPipeline()
		inactive := make(chan error, 1)
		p.AddLast(InactiveHandlerFunc(func(_ InactiveContext, err Exception) { inactive <- err }))
		c := NewAsyncWriteChannelWithDrainTimeout(2, true, time.Second)(1, t.Context(), p, transport.NewTransport(left, 0, 0), AsyncExecutor())
		p.ServeChannel(c)
		_, _ = c.Write1([]byte("a"))
		synctest.Wait()
		_, _ = c.Write1([]byte("b"))
		go c.Close(nil)
		synctest.Wait()
		time.Sleep(750 * time.Millisecond)
		if _, err := io.ReadFull(right, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(750 * time.Millisecond)
		select {
		case err := <-inactive:
			t.Fatalf("progress did not reset timeout: %v", err)
		default:
		}
		select {
		case err := <-inactive:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("inactive: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("stalled write did not expire")
		}
	})
}

func TestCloseInsideActivation(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	p := NewPipeline()
	var order []string
	p.AddLast(ActiveHandlerFunc(func(ctx ActiveContext) {
		ctx.Close(nil)
		ctx.HandleActive()
		order = append(order, "return")
	}), ActiveHandlerFunc(func(ActiveContext) { order = append(order, "late") }), InactiveHandlerFunc(func(InactiveContext, Exception) { order = append(order, "inactive") }))
	c := newChannelWith(t.Context(), p, transport.NewTransport(left, 0, 0), AsyncExecutor(), 1, 0, false)
	p.ServeChannel(c)
	if !slices.Equal(order, []string{"return", "inactive"}) {
		t.Fatalf("activation order %v", order)
	}
}

func TestConsumedEOF(t *testing.T) {
	left, right := net.Pipe()
	right.Close()
	p := NewPipeline()
	done := make(chan error, 1)
	p.AddLast(InboundHandlerFunc(func(ctx InboundContext, m Message) {
		_, _ = io.ReadAll(m.(io.Reader))
	}), InactiveHandlerFunc(func(_ InactiveContext, e Exception) { done <- e }))
	ch := NewChannel()(1, t.Context(), p, transport.NewTransport(left, 0, 0), AsyncExecutor())
	defer ch.Close(nil)
	p.ServeChannel(ch)
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("consumed EOF retried")
	}
}

func TestReadFromCountsAcceptedBytes(t *testing.T) {
	c, tr, _ := newPoolTestChannel(t.Context(), 0, false)
	defer c.Close(nil)
	tr.writeErr = io.ErrClosedPipe
	if n, err := c.ReadFrom(bytes.NewReader([]byte("test"))); n != 0 || err != tr.writeErr {
		t.Fatalf("%d %v", n, err)
	}
}
