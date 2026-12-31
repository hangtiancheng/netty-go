// Package frame splits streams into frames and preserves packet boundaries.
package frame

import (
	"bytes"
	"fmt"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// DelimiterCodec create delimiter codec
func DelimiterCodec(maxFrameLength int, delimiter string, stripDelimiter bool) codec.Codec {
	utils.AssertIf(maxFrameLength <= 0, "maxFrameLength must be a positive integer")
	utils.AssertIf(len(delimiter) <= 0, "delimiter must be nonempty string")
	utils.AssertIf(len(delimiter) > maxFrameLength, "delimiter exceeds frame limit")
	return &delimiterCodec{
		maxFrameLength: maxFrameLength,
		delimiter:      []byte(delimiter),
		stripDelimiter: stripDelimiter,
	}
}

type delimiterCodec struct {
	maxFrameLength int
	delimiter      []byte
	stripDelimiter bool
}

func (*delimiterCodec) CodecName() string {
	return "delimiter-codec"
}

func (d *delimiterCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {

	// wrap to io.Reader
	reader := utils.NewByteReader(utils.MustToReader(message))

	readBuff := make([]byte, 0, 16)
	for len(readBuff) < d.maxFrameLength {
		// read 1 byte
		b, err := reader.ReadByte()
		utils.Assert(err)

		// append to buffer
		readBuff = append(readBuff, b)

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

func (d *delimiterCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {

	// Queue body and delimiter together so concurrent writers cannot
	// interleave separate writes from an io.MultiReader.
	body := utils.MustToBytes(message)
	utils.AssertIf(len(body) > d.maxFrameLength-len(d.delimiter), "frame exceeds %d bytes", d.maxFrameLength)
	ctx.HandleWrite([][]byte{body, d.delimiter})
}
