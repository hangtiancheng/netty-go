package netty

import (
	"slices"
	"sync"
	"testing"
)

type oneHandler struct{}

func (h oneHandler) HandleActive(ctx ActiveContext) { ctx.HandleActive() }

type twoHandler struct{}

func (h twoHandler) HandleRead(ctx InboundContext, message Message) { ctx.HandleRead(message) }

type threeHandler struct{}

func (h threeHandler) HandleWrite(ctx OutboundContext, message Message) { ctx.HandleWrite(message) }

type fourHandler struct{}

func (h fourHandler) HandleException(ctx ExceptionContext, ex Exception) { ctx.HandleException(ex) }

type fiveHandler struct{}

func (h fiveHandler) HandleInactive(ctx InactiveContext, ex Exception) { ctx.HandleInactive(ex) }

func TestPipeline(t *testing.T) {

	pl := NewPipeline()

	if 2 != pl.Size() {
		t.Fatal("headHandler / tailHandler")
	}

	pl.AddHandler(-1, twoHandler{})
	pl.AddFirst(oneHandler{})

	if -1 != pl.IndexOf(func(handler Handler) bool {
		return false
	}) {
		t.Fatal("unexpected index")
	}

	if -1 != pl.LastIndexOf(func(handler Handler) bool {
		return false
	}) {
		t.Fatal("unexpected index")
	}

	if nil != pl.ContextAt(-1) {
		t.Fatal("unexpected result")
	}

	twoIndex := pl.IndexOf(func(handler Handler) bool {
		_, ok := handler.(twoHandler)
		return ok
	})

	if 2 != twoIndex {
		t.Fatal("twoHandler:", twoIndex)
	}

	pl.AddHandler(twoIndex, threeHandler{}, fourHandler{}, fiveHandler{})

	for i := 1; i < pl.Size()-1; i++ {
		handler := pl.ContextAt(i).Handler()
		switch handler.(type) {
		case oneHandler:
			if 1 != i {
				t.Fatal("unexpected position: ", i, "want: ", 1)
			}
		case twoHandler:
			if 2 != i {
				t.Fatal("unexpected position: ", i, "want: ", 2)
			}
		case threeHandler:
			if 3 != i {
				t.Fatal("unexpected position: ", i, "want: ", 3)
			}
		case fourHandler:
			if 4 != i {
				t.Fatal("unexpected position: ", i, "want: ", 4)
			}
		case fiveHandler:
			if 5 != i {
				t.Fatal("unexpected position: ", i, "want: ", 5)
			}
		default:
			t.Fatal("invalid handler")
		}
	}

}

func BenchmarkPipeline(b *testing.B) {

	pl := NewPipeline().AddLast(oneHandler{}, twoHandler{}, threeHandler{}, fourHandler{}, fiveHandler{})

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		pl.FireChannelActive()
	}
}

func TestPipelineInsertionOrder(t *testing.T) {
	p := NewPipeline()
	var calls []int
	event := func(i int) Handler {
		return EventHandlerFunc(func(ctx EventContext, e Event) {
			calls = append(calls, i)
			ctx.HandleEvent(e)
		})
	}
	p.AddLast(event(3)).AddFirst(event(1), event(2))
	p.FireChannelEvent(nil)
	if !slices.Equal(calls, []int{1, 2, 3}) {
		t.Errorf("event order %v", calls)
	}
	if p.ContextAt(-2) != nil {
		t.Error("negative index returned a context")
	}
}

func TestPipelineConcurrentInsertion(t *testing.T) {
	p := NewPipeline()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 40 {
				p.AddLast(oneHandler{})
				p.AddFirst(twoHandler{})
				p.FireChannelActive()
				p.ContextAt(p.Size() - 1)
				p.LastIndexOf(func(Handler) bool { return false })
			}
		})
	}
	wg.Wait()
	if p.Size() != 322 {
		t.Fatalf("pipeline size %d", p.Size())
	}
}
