package format

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec/frame"
	"github.com/hangtiancheng/netty-go/internal/utils"
	"github.com/hangtiancheng/netty-go/transport"
)

func TestJsonCodec_HandleWrite(t *testing.T) {

	var cases = []struct {
		useNumber             bool
		disAllowUnknownFields bool
		input                 []byte
		output                any
	}{
		{useNumber: true, disAllowUnknownFields: false, output: map[string]any{"key": 123456789}},
		{useNumber: false, disAllowUnknownFields: false, output: map[string]any{"key": 123456789}},
		{useNumber: false, disAllowUnknownFields: true, output: map[string]any{"key": 123456789}},
	}

	for index, c := range cases {
		codec := JSONCodec(c.useNumber, c.disAllowUnknownFields)
		t.Run(fmt.Sprint(codec.CodecName(), "#", index), func(t *testing.T) {
			ctx := MockHandlerContext{
				MockHandleRead: func(message netty.Message) {
					if dst := utils.AssertBytes(json.Marshal(message)); !bytes.Equal(dst, c.input) {
						t.Fatalf("%v != %v", dst, c.input)
					}
				},

				MockHandleWrite: func(message netty.Message) {
					c.input = utils.MustToBytes(message)
				},
			}
			codec.HandleWrite(ctx, c.output)
			codec.HandleRead(ctx, c.input)
		})
	}
}

func TestConsecutiveJSONObjects(t *testing.T) {
	// The first Decode reads ahead into a second, larger object.
	input := bytes.NewReader([]byte("{\"id\":1}\n {\"id\":2,\"value\":\"" + strings.Repeat("a", 1024) + "\"}\n"))
	var got []string
	JSONCodec(true, false).HandleRead(MockHandlerContext{MockHandleRead: func(m netty.Message) {
		got = append(got, m.(map[string]any)["id"].(json.Number).String())
	}}, input)
	if strings.Join(got, ",") != "1,2" {
		t.Fatalf("decoded objects %v", got)
	}
}

type packetInput struct {
	transport.Transport
	packets []string
}

func (p *packetInput) Read(b []byte) (int, error) {
	if len(p.packets) == 0 {
		return 0, net.ErrClosed
	}
	packet := p.packets[0]
	p.packets = p.packets[1:]
	return copy(b, packet), io.EOF
}

func TestPacketJSONErrorDoesNotCloseSession(t *testing.T) {
	left, right := net.Pipe()
	defer right.Close()
	input := &packetInput{Transport: transport.NewTransport(left, 0, 0), packets: []string{"  ", "{}"}}
	pl := netty.NewPipeline()
	var decoded, failures int
	done := make(chan struct{})
	pl.AddLast(frame.PacketCodec(32), JSONCodec(false, false), netty.InboundHandlerFunc(func(ctx netty.InboundContext, m netty.Message) {
		decoded++
		ctx.Close(nil)
	}), netty.ExceptionHandlerFunc(func(ctx netty.ExceptionContext, ex netty.Exception) {
		if ex != io.EOF {
			t.Errorf("unexpected error: %v", ex)
			ctx.Close(ex)
		}
		failures++
	}), netty.InactiveHandlerFunc(func(netty.InactiveContext, netty.Exception) { close(done) }))
	ch := netty.NewChannel()(1, t.Context(), pl, input, netty.AsyncExecutor())
	defer ch.Close(nil)
	pl.ServeChannel(ch)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}
	if decoded != 1 || failures != 1 {
		t.Fatalf("decoded %d, errors %d", decoded, failures)
	}
}

func TestJSONCloseStopsDispatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := net.Pipe()
		defer right.Close()
		pl := netty.NewPipeline()
		var got int
		pl.AddLast(JSONCodec(false, false), netty.InboundHandlerFunc(func(ctx netty.InboundContext, m netty.Message) {
			got++
			ctx.Close(nil)
		}))
		ch := netty.NewChannel()(1, t.Context(), pl, transport.NewTransport(left, 0, 0), netty.AsyncExecutor())
		defer ch.Close(nil)
		pl.ServeChannel(ch)
		if _, err := right.Write([]byte("{}{}")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got != 1 {
			t.Fatalf("delivered %d objects", got)
		}
	})
}

func TestJSONBeyondDecoderBuffer(t *testing.T) {
	n := 0
	JSONCodec(false, false).HandleRead(MockHandlerContext{MockHandleRead: func(netty.Message) { n++ }}, "{}"+strings.Repeat(" ", 1024)+"{}")
	if n != 2 {
		t.Fatalf("got %d objects", n)
	}
}
