package main

import (
	"encoding/binary"
	"fmt"
	"log"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec/format"
	"github.com/hangtiancheng/netty-go/codec/frame"
)

func main() {

	// setup child pipeline initializer.
	childInitializer := func(channel netty.Channel) {
		channel.Pipeline().
			AddLast(frame.LengthFieldCodec(binary.LittleEndian, 1024, 0, 2, 0, 2)).
			AddLast(format.TextCodec()).
			AddLast(EchoHandler{"Server"})
	}

	// setup client pipeline initializer.
	clientInitializer := func(channel netty.Channel) {
		channel.Pipeline().
			AddLast(frame.LengthFieldCodec(binary.LittleEndian, 1024, 0, 2, 0, 2)).
			AddLast(format.TextCodec()).
			AddLast(EchoHandler{"Client"})
	}

	// new bootstrap
	var bootstrap = netty.NewBootstrap(netty.WithChildInitializer(childInitializer), netty.WithClientInitializer(clientInitializer))

	defer bootstrap.Shutdown()
	listener := bootstrap.Listen("127.0.0.1:6565")
	if err := listener.Acquire(); err != nil {
		log.Fatal(err)
	}
	listener.Async(func(err error) {
		if err != nil && err != netty.ErrServerClosed {
			log.Fatal(err)
		}
	})
	client, err := bootstrap.Connect(listener.Addr().String())
	if err != nil {
		log.Fatal(err)
	}
	<-client.Context().Done()

}

type EchoHandler struct {
	role string
}

func (l EchoHandler) HandleActive(ctx netty.ActiveContext) {
	fmt.Println(l.role, "->", "active:", ctx.Channel().RemoteAddr())

	ctx.Write("Hello I'm " + l.role)
	ctx.HandleActive()
}

func (l EchoHandler) HandleRead(ctx netty.InboundContext, message netty.Message) {
	fmt.Println(l.role, "->", "handle read:", message)
	ctx.HandleRead(message)
}

func (l EchoHandler) HandleInactive(ctx netty.InactiveContext, ex netty.Exception) {
	fmt.Println(l.role, "->", "inactive:", ctx.Channel().RemoteAddr(), ex)
	ctx.HandleInactive(ex)
}
