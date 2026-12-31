package frame

import (
	"bytes"
	"io"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec"
	"github.com/hangtiancheng/netty-go/internal/utils"
	bufferpool "github.com/libp2p/go-buffer-pool"
)

// VariableLengthCodec create maximum received length codec
func VariableLengthCodec(maxReadLength int) codec.Codec {
	utils.AssertIf(maxReadLength <= 0, "maxReadLength must be a positive integer")
	return &variableLengthCodec{maxReadLength: maxReadLength}
}

type variableLengthCodec struct {
	maxReadLength int // maximum received length
}

func (*variableLengthCodec) CodecName() string {
	return "variable-length-codec"
}

func (v *variableLengthCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {

	reader := utils.MustToReader(message)
	buf := bufferpool.Get(v.maxReadLength)
	defer bufferpool.Put(buf)
	n, err := reader.Read(buf)
	if n == 0 || err != io.EOF {
		utils.Assert(err)
	}
	ctx.HandleRead(bytes.Clone(buf[:n]))
}

func (*variableLengthCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {
	ctx.HandleWrite(message)
}
