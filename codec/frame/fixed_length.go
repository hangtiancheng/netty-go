package frame

import (
	"bytes"
	"io"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// FixedLengthCodec create fixed length codec
func FixedLengthCodec(length int) codec.Codec {
	utils.AssertIf(length <= 0, "invalid fixed length")
	return &fixedLengthCodec{length}
}

type fixedLengthCodec struct {
	length int
}

func (*fixedLengthCodec) CodecName() string {
	return "fixed-length-codec"
}

func (f *fixedLengthCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {
	ctx.HandleRead(readFrame(utils.MustToReader(message), int64(f.length)))
}

func (f *fixedLengthCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {
	data := utils.MustToBytes(message)
	utils.AssertIf(len(data) != f.length, "expected %d bytes, got %d", f.length, len(data))
	ctx.HandleWrite(data)
}

// Consume the entire frame before dispatch. A handler may ignore the
// payload or keep the reader without affecting the next frame.
func readFrame(r io.Reader, size int64) *bytes.Reader {
	// Grow with the actual input instead of allocating the declared length up front.
	data, err := io.ReadAll(io.LimitReader(r, size))
	utils.Assert(err)
	if int64(len(data)) != size {
		panic(io.ErrUnexpectedEOF)
	}
	return bytes.NewReader(data)
}
