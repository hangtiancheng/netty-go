package netty

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hangtiancheng/netty-go/internal/utils"
	"github.com/hangtiancheng/netty-go/transport"
	"github.com/hangtiancheng/netty-go/transport/tcp"
)

func TestBootstrap(t *testing.T) {

	idle := make(chan struct{}, 2)
	pipelineInitializer := func(channel Channel) {
		channel.Pipeline().
			AddLast(delimiterCodec{maxFrameLength: 1024, delimiter: []byte("$"), stripDelimiter: true}).
			AddLast(ReadIdleHandler(time.Second), WriteIdleHandler(time.Second)).
			AddLast(&textCodec{}).
			AddLast(&echoHandler{}).
			AddLast(&eventHandler{done: idle})
	}

	tcpOptions := &tcp.Options{
		Timeout:         time.Second * 3,
		KeepAlive:       true,
		KeepAlivePeriod: time.Second * 5,
		Linger:          0,
		NoDelay:         true,
		SockBuf:         1024,
	}

	bs := NewBootstrap(
		WithChildInitializer(pipelineInitializer),
		WithClientInitializer(pipelineInitializer),
		WithTransport(tcp.New()),
	)

	defer bs.Shutdown()
	l := bs.Listen("127.0.0.1:0", tcp.WithOptions(tcpOptions))

	if err := l.Acquire(); nil != err {
		t.Fatal(err)
	}

	stopped := make(chan error, 1)
	l.Async(func(err error) { stopped <- err })
	ch, err := bs.Connect(l.Addr().String(), transport.WithAttachment("netty-go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Write("https://netty-go.com"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-idle:
	case <-time.After(5 * time.Second):
		t.Fatal("missing idle events")
	}
	bs.Shutdown()
	select {
	case err := <-stopped:
		if err != ErrServerClosed {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not stop")
	}
}

type eventHandler struct {
	idleEvent int32
	done      chan struct{}
}

func (e *eventHandler) HandleEvent(ctx EventContext, event Event) {

	switch event.(type) {
	case ReadIdleEvent:
		fmt.Println("read idle event", " isActive: ", ctx.Channel().IsActive())
		if 2 == atomic.AddInt32(&e.idleEvent, 1) {
			e.done <- struct{}{}
			panic("read/write idle")
		}
	case WriteIdleEvent:
		fmt.Println("write idle event", " isActive: ", ctx.Channel().IsActive())
		if 2 == atomic.AddInt32(&e.idleEvent, 1) {
			e.done <- struct{}{}
			panic("read/write idle")
		}
	default:
		panic(event)
	}
}

type echoHandler struct {
}

func (e echoHandler) HandleActive(ctx ActiveContext) {
	fmt.Println("active: ", ctx.Channel().ID(), ctx.Channel().LocalAddr(), "->", ctx.Channel().RemoteAddr(), " isActive: ", ctx.Channel().IsActive())

	ctx.SetAttachment("https://netty-go.com")
	if ctx.Attachment().(string) != "https://netty-go.com" {
		panic("set attachment fail")
	}

	ctx.HandleActive()
}

func (e echoHandler) HandleRead(ctx InboundContext, message Message) {
	fmt.Println("read: ", ctx.Channel().ID(), message, " isActive: ", ctx.Channel().IsActive())
	ctx.HandleRead(message)
}

func (e echoHandler) HandleWrite(ctx OutboundContext, message Message) {
	fmt.Println("write: ", ctx.Channel().ID(), message, " isActive: ", ctx.Channel().IsActive())
	ctx.HandleWrite(message)
}

func (e echoHandler) HandleException(ctx ExceptionContext, ex Exception) {
	fmt.Println("exception: ", ctx.Channel().ID(), ex, " isActive: ", ctx.Channel().IsActive())
	ctx.Channel().Close(ex)
}

func (e echoHandler) HandleInactive(ctx InactiveContext, ex Exception) {
	fmt.Println("inactive: ", ctx.Channel().ID(), ex, " isActive: ", ctx.Channel().IsActive())
	ctx.HandleInactive(ex)
}

type delimiterCodec struct {
	maxFrameLength int
	delimiter      []byte
	stripDelimiter bool
}

func (delimiterCodec) CodecName() string {
	return "delimiter-codec"
}

func (d delimiterCodec) HandleRead(ctx InboundContext, message Message) {

	// wrap to io.Reader
	reader := utils.MustToReader(message)

	readBuff := make([]byte, 0, 16)
	tempBuff := make([]byte, 1)
	for len(readBuff) < d.maxFrameLength {
		// read 1 byte
		n := utils.AssertLength(reader.Read(tempBuff[:]))

		// append to buffer
		readBuff = append(readBuff, tempBuff[:n]...)

		// check delimiter in received buffer
		if len(readBuff) >= len(d.delimiter) && bytes.Equal(d.delimiter, readBuff[len(readBuff)-len(d.delimiter):]) {

			// strip delimiter
			if d.stripDelimiter {
				readBuff = readBuff[:len(readBuff)-len(d.delimiter)]
			}

			// post message
			ctx.HandleRead(bytes.NewReader(readBuff))
			return
		}
	}

	utils.Assert(fmt.Errorf("frame length too large, readBuffLength(%d) >= maxFrameLength(%d)",
		len(readBuff), d.maxFrameLength))

}

func (d delimiterCodec) HandleWrite(ctx OutboundContext, message Message) {

	switch r := message.(type) {
	case []byte:
		ctx.HandleWrite([][]byte{
			// body
			r,
			// delimiter
			d.delimiter,
		})
	default:
		ctx.HandleWrite(io.MultiReader(
			// body
			utils.MustToReader(message),
			// delimiter
			bytes.NewReader(d.delimiter)),
		)
	}
}

type textCodec struct{}

func (textCodec) CodecName() string {
	return "text-codec"
}

func (textCodec) HandleRead(ctx InboundContext, message Message) {

	// read text bytes
	textBytes := utils.MustToBytes(message)

	// convert from []byte to string
	sb := strings.Builder{}
	sb.Write(textBytes)

	// post text
	ctx.HandleRead(sb.String())
}

func (textCodec) HandleWrite(ctx OutboundContext, message Message) {

	switch s := message.(type) {
	case string:
		ctx.HandleWrite(strings.NewReader(s))
	default:
		ctx.HandleWrite(message)
	}
}
