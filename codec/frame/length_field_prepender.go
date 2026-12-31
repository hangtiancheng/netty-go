package frame

import (
	"encoding/binary"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// LengthFieldPrepender for LengthFieldCodec
//
// An encoder to prepends the length of the message
func LengthFieldPrepender(
	byteOrder binary.ByteOrder,
	lengthFieldLength int,
	lengthAdjustment int,
	lengthIncludesLengthFieldLength bool,
) netty.OutboundHandler {
	utils.AssertIf(byteOrder == nil && lengthFieldLength != 1, "missing byte order")
	utils.AssertIf(lengthFieldLength != 1 && lengthFieldLength != 2 &&
		lengthFieldLength != 4 && lengthFieldLength != 8, "lengthFieldLength must be either 1, 2, 4, or 8")
	return &lengthFieldPrepender{
		byteOrder:                       byteOrder,
		lengthFieldLength:               lengthFieldLength,
		lengthAdjustment:                lengthAdjustment,
		lengthIncludesLengthFieldLength: lengthIncludesLengthFieldLength,
	}
}

type lengthFieldPrepender struct {
	byteOrder                       binary.ByteOrder
	lengthFieldLength               int
	lengthAdjustment                int
	lengthIncludesLengthFieldLength bool
}

func (l *lengthFieldPrepender) HandleWrite(ctx netty.OutboundContext, message netty.Message) {

	bodyBytes := utils.MustToBytes(message)

	length := int64(len(bodyBytes)) + int64(l.lengthAdjustment)
	if l.lengthIncludesLengthFieldLength {
		length += int64(l.lengthFieldLength)
	}

	// head buffer
	lengthBuff := packFieldLength(l.byteOrder, l.lengthFieldLength, length)

	// HEAD | BODY
	ctx.HandleWrite([][]byte{lengthBuff, bodyBytes})
}
