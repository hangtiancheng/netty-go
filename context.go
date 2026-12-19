package netty

import "sync/atomic"

type (
	// HandlerContext defines a base handler context
	HandlerContext interface {
		Channel() Channel
		Handler() Handler
		Write(message Message)
		Trigger(event Event)
		Close(err error)
		Attachment() Attachment
		SetAttachment(Attachment)
	}

	// ActiveContext defines an active handler
	ActiveContext interface {
		HandlerContext
		HandleActive()
	}

	// InboundContext defines an inbound handler
	InboundContext interface {
		HandlerContext
		HandleRead(message Message)
	}

	// OutboundContext defines an outbound handler
	OutboundContext interface {
		HandlerContext
		HandleWrite(message Message)
	}

	// ExceptionContext defines an exception handler
	ExceptionContext interface {
		HandlerContext
		HandleException(ex Exception)
	}

	// InactiveContext defines an inactive handler
	InactiveContext interface {
		HandlerContext
		HandleInactive(ex Exception)
	}

	// EventContext defines an event handler
	EventContext interface {
		HandlerContext
		HandleEvent(event Event)
	}
)

// handlerContext impl HandlerContext
type handlerContext struct {
	pipeline       Pipeline
	handler        Handler
	prev           atomic.Pointer[handlerContext]
	next           atomic.Pointer[handlerContext]
	cast2Active    ActiveHandler
	cast2Inbound   InboundHandler
	cast2Outbound  OutboundHandler
	cast2Exception ExceptionHandler
	cast2Inactive  InactiveHandler
	cast2Event     EventHandler
}

func newHandlerContext(p Pipeline, handler Handler, prev, next *handlerContext) *handlerContext {
	hc := &handlerContext{
		pipeline: p,
		handler:  handler,
	}
	hc.prev.Store(prev)
	hc.next.Store(next)

	hc.cast2Active, _ = handler.(ActiveHandler)
	hc.cast2Inbound, _ = handler.(InboundHandler)
	hc.cast2Outbound, _ = handler.(OutboundHandler)
	hc.cast2Exception, _ = handler.(ExceptionHandler)
	hc.cast2Inactive, _ = handler.(InactiveHandler)
	hc.cast2Event, _ = handler.(EventHandler)
	return hc
}

func (hc *handlerContext) prevContext() *handlerContext {
	return hc.prev.Load()
}

func (hc *handlerContext) nextContext() *handlerContext {
	return hc.next.Load()
}

func (hc *handlerContext) Write(message Message) {

	defer func() {
		if err := recover(); nil != err {
			hc.Channel().Pipeline().FireChannelException(AsException(err))
		}
	}()

	var next = hc

	for {
		if next = next.prevContext(); nil == next {
			break
		}

		if handler := next.cast2Outbound; nil != handler {
			handler.HandleWrite(next, message)
			break
		}
	}
}

func (hc *handlerContext) Trigger(event Event) {

	defer func() {
		if err := recover(); nil != err {
			hc.Channel().Pipeline().FireChannelException(AsException(err))
		}
	}()

	var next = hc

	for {
		if next = next.nextContext(); nil == next {
			break
		}

		if handler := next.cast2Event; nil != handler {
			handler.HandleEvent(next, event)
			break
		}
	}
}

func (hc *handlerContext) Close(err error) {
	hc.Channel().Close(err)
}

func (hc *handlerContext) Channel() Channel {
	return hc.pipeline.Channel()
}

func (hc *handlerContext) Handler() Handler {
	return hc.handler
}

func (hc *handlerContext) Attachment() Attachment {
	return hc.Channel().Attachment()
}

func (hc *handlerContext) SetAttachment(v Attachment) {
	hc.Channel().SetAttachment(v)
}

func (hc *handlerContext) HandleActive() {
	if ch := hc.Channel(); ch != nil && (!ch.IsActive() || ch.Context().Err() != nil) {
		return
	}

	var next = hc

	for {
		if next = next.nextContext(); nil == next {
			break
		}

		if handler := next.cast2Active; nil != handler {
			handler.HandleActive(next)
			break
		}
	}
}

func (hc *handlerContext) HandleRead(message Message) {
	var next = hc

	for {
		if next = next.nextContext(); nil == next {
			break
		}

		if handler := next.cast2Inbound; nil != handler {
			handler.HandleRead(next, message)
			break
		}
	}
}

func (hc *handlerContext) HandleWrite(message Message) {
	var prev = hc

	for {
		if prev = prev.prevContext(); nil == prev {
			break
		}

		if handler := prev.cast2Outbound; nil != handler {
			handler.HandleWrite(prev, message)
			break
		}
	}
}

func (hc *handlerContext) HandleException(ex Exception) {
	var next = hc

	for {
		if next = next.nextContext(); nil == next {
			break
		}

		if handler := next.cast2Exception; nil != handler {
			handler.HandleException(next, ex)
			break
		}
	}
}

func (hc *handlerContext) HandleInactive(ex Exception) {
	var next = hc

	for {
		if next = next.nextContext(); nil == next {
			break
		}

		if handler := next.cast2Inactive; nil != handler {
			handler.HandleInactive(next, ex)
			break
		}
	}
}

func (hc *handlerContext) HandleEvent(event Event) {
	var next = hc

	for {
		if next = next.nextContext(); nil == next {
			break
		}

		if handler := next.cast2Event; nil != handler {
			handler.HandleEvent(next, event)
			break
		}
	}
}
