package netty

import (
	"errors"
	"fmt"
	"sync"

	"github.com/hangtiancheng/netty-go/internal/utils"
)

// Pipeline defines a message processing pipeline.
type Pipeline interface {

	// AddFirst add a handler to the first.
	AddFirst(handlers ...Handler) Pipeline

	// AddLast add a handler to the last.
	AddLast(handlers ...Handler) Pipeline

	// AddHandler add handlers in position.
	AddHandler(position int, handlers ...Handler) Pipeline

	// IndexOf find fist index of handler.
	IndexOf(func(Handler) bool) int

	// LastIndexOf find last index of handler.
	LastIndexOf(func(Handler) bool) int

	// ContextAt get context by position.
	ContextAt(position int) HandlerContext

	// Size of handler
	Size() int

	// Channel get channel.
	Channel() Channel

	// ServeChannel serve the channel.
	ServeChannel(channel Channel)

	FireChannelActive()
	FireChannelRead(message Message)
	FireChannelWrite(message Message)
	FireChannelException(ex Exception)
	FireChannelInactive(ex Exception)
	FireChannelEvent(event Event)
}

// NewPipeline create a pipeline.
func NewPipeline() Pipeline {

	p := &pipeline{}
	p.head = newHandlerContext(p, headHandler{}, nil, nil)
	p.tail = newHandlerContext(p, tailHandler{}, nil, nil)

	p.head.next.Store(p.tail)
	p.tail.prev.Store(p.head)

	// head + tail
	p.size = 2
	return p
}

// pipeline to implement Pipeline
type pipeline struct {
	mu           sync.RWMutex
	inboundReady chan struct{}
	hasInbound   bool
	head         *handlerContext
	tail         *handlerContext
	channel      Channel
	size         int
}

// AddFirst retains the supplied order, as do AddLast and AddHandler.
func (p *pipeline) AddFirst(handlers ...Handler) Pipeline {
	return p.AddHandler(0, handlers...)
}

func (p *pipeline) AddLast(handlers ...Handler) Pipeline {
	return p.AddHandler(-1, handlers...)
}

// AddHandler inserts after position. -1 and the tail index both append.
func (p *pipeline) AddHandler(position int, handlers ...Handler) Pipeline {
	checkHandler(handlers...)
	p.mu.Lock()
	defer p.mu.Unlock()
	utils.AssertIf(position < -1 || position >= p.size, "invalid position: %d", position)
	if len(handlers) == 0 {
		return p
	}

	prev := p.head
	if position == -1 || position == p.size-1 {
		prev = p.tail.prevContext()
	} else {
		for range position {
			prev = prev.nextContext()
		}
	}
	next := prev.nextContext()
	// Build the complete chain before publishing it in either direction.
	// Dispatch never holds the pipeline lock across user code.
	first := newHandlerContext(p, handlers[0], prev, next)
	last := first
	for _, h := range handlers[1:] {
		node := newHandlerContext(p, h, last, next)
		last.next.Store(node)
		last = node
	}
	prev.next.Store(first)
	next.prev.Store(last)
	p.size += len(handlers)
	if !p.hasInbound {
		for _, h := range handlers {
			if _, ok := h.(InboundHandler); ok {
				p.hasInbound = true
				if p.inboundReady != nil {
					close(p.inboundReady)
				}
				break
			}
		}
	}
	return p
}

// A write-only channel can acquire its first reader after activation.
func (p *pipeline) WaitForInbound(done <-chan struct{}) {
	p.mu.Lock()
	if p.hasInbound {
		p.mu.Unlock()
		return
	}
	if p.inboundReady == nil {
		p.inboundReady = make(chan struct{})
	}
	ready := p.inboundReady
	p.mu.Unlock()
	select {
	case <-ready:
	case <-done:
	}
}

// Predicates may themselves modify the pipeline.
func (p *pipeline) handlers() []Handler {
	p.mu.RLock()
	defer p.mu.RUnlock()
	handlers := make([]Handler, 0, p.size)
	for node := p.head; node != nil; node = node.nextContext() {
		handlers = append(handlers, node.handler)
	}
	return handlers
}

func (p *pipeline) IndexOf(comp func(Handler) bool) int {
	for i, h := range p.handlers() {
		if comp(h) {
			return i
		}
	}
	return -1
}

func (p *pipeline) LastIndexOf(comp func(Handler) bool) int {
	handlers := p.handlers()
	for i := len(handlers) - 1; i >= 0; i-- {
		if comp(handlers[i]) {
			return i
		}
	}
	return -1
}

func (p *pipeline) ContextAt(position int) HandlerContext {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if position < 0 || position >= p.size {
		return nil
	}
	node := p.head
	for range position {
		node = node.nextContext()
	}
	return node
}

func (p *pipeline) Size() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.size
}

func (p *pipeline) Channel() Channel {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.channel
}

func (p *pipeline) ServeChannel(channel Channel) {
	p.mu.Lock()
	if p.channel != nil {
		p.mu.Unlock()
		panic(fmt.Errorf("already attached channel"))
	}
	p.channel = channel
	p.mu.Unlock()
	channel.serveChannel()
}

func (p *pipeline) FireChannelActive() {
	p.head.HandleActive()
}

func (p *pipeline) FireChannelRead(message Message) {
	p.head.HandleRead(message)
}

func (p *pipeline) FireChannelWrite(message Message) {
	p.tail.HandleWrite(message)
}

func (p *pipeline) FireChannelException(ex Exception) {
	// A second panic must not escape to a writer or timer goroutine.
	defer func() {
		if failure := recover(); failure != nil {
			if ch := p.Channel(); ch != nil {
				ch.Close(errors.Join(ex, AsException(failure)))
			} else {
				panic(failure)
			}
		}
	}()
	p.head.HandleException(ex)
}

func (p *pipeline) FireChannelInactive(ex Exception) {
	p.head.HandleInactive(ex)
}

func (p *pipeline) FireChannelEvent(event Event) {
	p.head.HandleEvent(event)
}

// checkHandler to checking handlers
func checkHandler(handlers ...Handler) {

	for index, h := range handlers {
		switch h.(type) {
		case ActiveHandler:
		case InboundHandler:
		case OutboundHandler:
		case ExceptionHandler:
		case InactiveHandler:
		case EventHandler:
		default:
			utils.Assert(fmt.Errorf("unrecognized Handler: %d:%T", index, h))
		}
	}
}
