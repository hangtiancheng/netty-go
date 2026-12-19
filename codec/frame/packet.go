package frame

import (
	"bytes"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// PacketCodec create packet codec
func PacketCodec(readBuffSize int) codec.Codec {
	utils.AssertIf(readBuffSize < 0, "negative packet buffer size")
	return &packetCodec{readBuffSize: readBuffSize}
}

type packetCodec struct {
	readBuffSize int
}

func (packetCodec) CodecName() string {
	return "packet-codec"
}

func (p packetCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {
	buffer := bytes.NewBuffer(make([]byte, 0, p.readBuffSize))
	// read packet
	reader := utils.MustToReader(message)
	utils.AssertLong(buffer.ReadFrom(reader))
	if packets, ok := reader.(interface{ EndPacket() }); ok {
		packets.EndPacket()
	}
	// post packet
	ctx.HandleRead(buffer)
}

func (packetCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {
	// A length prefix and its body belong in the same datagram. Packet
	// transports treat each element of a Writev batch as a separate message.
	ctx.HandleWrite(utils.MustToBytes(message))
}
