package xhttp

import (
	"bufio"
	"net/http"
	"sync"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// HTTP/1 responses correspond to requests in wire order. In particular, a
// HEAD response has no body even if it advertises a non-zero Content-Length.
type clientCodec struct {
	connections sync.Map // netty.Channel -> *clientRequests
}

type clientRequests struct {
	writeMu sync.Mutex
	mu      sync.Mutex
	pending []*http.Request
}

func (*clientCodec) CodecName() string { return "http-client-codec" }

func (c *clientCodec) HandleInactive(ctx netty.InactiveContext, ex netty.Exception) {
	c.connections.Delete(ctx.Channel())
	ctx.HandleInactive(ex)
}

func (c *clientCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {
	req, ok := message.(*http.Request)
	if !ok {
		ctx.HandleWrite(message)
		return
	}
	ch := ctx.Channel()
	value, _ := c.connections.LoadOrStore(ch, new(clientRequests))
	q := value.(*clientRequests)
	// Serialize whole requests without holding the queue lock during I/O.
	q.writeMu.Lock()
	defer q.writeMu.Unlock()
	q.mu.Lock()
	q.pending = append(q.pending, req)
	q.mu.Unlock()
	if err := req.Write(ch.Writer()); err != nil {
		// A partially written request leaves the stream out of sync.
		c.connections.Delete(ch)
		ch.Close(err)
		panic(err)
	}
}

func (c *clientCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {
	reader := bufio.NewReader(utils.MustToReader(message))
	for {
		// The read loop typically starts before the first request is sent.
		_, err := reader.Peek(1)
		utils.Assert(err)
		value, _ := c.connections.Load(ctx.Channel())
		q, _ := value.(*clientRequests)
		var req *http.Request
		if q != nil {
			q.mu.Lock()
			if len(q.pending) != 0 {
				req = q.pending[0]
			}
			q.mu.Unlock()
		}
		response, err := http.ReadResponse(reader, req)
		utils.Assert(err)
		if req != nil && !informational(response.StatusCode) {
			q.mu.Lock()
			q.pending[0] = nil
			q.pending = q.pending[1:]
			q.mu.Unlock()
		}
		ctx.HandleRead(response)
		// Consume unread data before parsing bytes prefetched by bufio.
		utils.Assert(response.Body.Close())
		if response.Close {
			if ctx.Channel() != nil {
				ctx.Close(nil)
			}
			return
		}
		if reader.Buffered() == 0 {
			return
		}
	}
}
