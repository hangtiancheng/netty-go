package frame

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// LengthFieldCodec reads frames of offset + width + field + adjustment bytes.
// Writes take a prefix of offset bytes followed by the body. The codec
// inserts the encoded body length minus adjustment after the prefix.
func LengthFieldCodec(
	byteOrder binary.ByteOrder, // Byte order of the length field
	maxFrameLength int, // Maximum total frame size in bytes
	lengthFieldOffset int, // Bytes before the length field
	lengthFieldLength int, // Field width in bytes (1, 2, 4 or 8)
	lengthAdjustment int, // Add this value to the field to get the payload size
	initialBytesToStrip int, // Bytes to skip before forwarding the frame
) codec.Codec {
	utils.AssertIf(byteOrder == nil && lengthFieldLength != 1, "missing byte order")
	utils.AssertIf(maxFrameLength <= 0, "maxFrameLength must be a positive integer")
	utils.AssertIf(lengthFieldOffset < 0, "lengthFieldOffset must be a non-negative integer")
	utils.AssertIf(initialBytesToStrip < 0, "initialBytesToStrip must be a non-negative integer")
	utils.AssertIf(lengthFieldLength != 1 && lengthFieldLength != 2 &&
		lengthFieldLength != 4 && lengthFieldLength != 8, "lengthFieldLength must be either 1, 2, 4, or 8")
	utils.AssertIf(lengthFieldOffset > maxFrameLength-lengthFieldLength,
		"maxFrameLength must be equal to or greater than lengthFieldOffset + lengthFieldLength")

	return &lengthFieldCodec{
		byteOrder:           byteOrder,
		maxFrameLength:      maxFrameLength,
		lengthFieldOffset:   lengthFieldOffset,
		lengthFieldLength:   lengthFieldLength,
		lengthAdjustment:    lengthAdjustment,
		initialBytesToStrip: initialBytesToStrip,
	}
}

type lengthFieldCodec struct {
	byteOrder           binary.ByteOrder
	maxFrameLength      int
	lengthFieldOffset   int
	lengthFieldLength   int
	lengthAdjustment    int
	initialBytesToStrip int
}

func (*lengthFieldCodec) CodecName() string {
	return "length-field-codec"
}

func (l *lengthFieldCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {

	// unwrap to reader
	reader := utils.MustToReader(message)

	// lengthFieldEndOffset
	lengthFieldEndOffset := l.lengthFieldOffset + l.lengthFieldLength

	headerBuffer := make([]byte, lengthFieldEndOffset)
	n, err := io.ReadFull(reader, headerBuffer)

	utils.AssertIf(n != len(headerBuffer) || nil != err, "read header fail, headerLength: %d, read: %d, error: %w", len(headerBuffer), n, err)

	lengthFieldBuff := headerBuffer[l.lengthFieldOffset:lengthFieldEndOffset]

	frameLength := unpackFieldLength(l.byteOrder, l.lengthFieldLength, lengthFieldBuff)

	utils.AssertIf(frameLength < 0, "negative pre-adjustment length field: %d", frameLength)

	frameLength += int64(l.lengthAdjustment)
	frameLength += int64(lengthFieldEndOffset)

	utils.AssertIf(frameLength < int64(lengthFieldEndOffset),
		"Adjusted frame length (%d) is less than lengthFieldEndOffset: %d", frameLength, lengthFieldEndOffset)

	utils.AssertIf(frameLength > int64(l.maxFrameLength),
		"Frame length too large, frameLength(%d) > maxFrameLength(%d)", frameLength, l.maxFrameLength)

	utils.AssertIf(int64(l.initialBytesToStrip) > frameLength,
		"Adjusted frame length (%d) is less than initialBytesToStrip: %d", frameLength, l.initialBytesToStrip)

	body := readFrame(reader, frameLength-int64(lengthFieldEndOffset))
	frameReader := io.MultiReader(
		// lengthFieldOffset + lengthFieldLength
		bytes.NewReader(headerBuffer),
		// frameLength - len(headerBuffer)
		body,
	)

	// strip bytes
	if l.initialBytesToStrip > 0 {
		n, err := io.CopyN(io.Discard, frameReader, int64(l.initialBytesToStrip))
		utils.AssertIf(nil != err || int64(l.initialBytesToStrip) != n, "initialBytesToStrip: %d -> %d, %w", l.initialBytesToStrip, n, err)
	}

	ctx.HandleRead(io.LimitReader(frameReader, frameLength-int64(l.initialBytesToStrip)))
}

// The caller supplies any prefix before the length field, followed by the payload.
func (l *lengthFieldCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {
	data := utils.MustToBytes(message)
	utils.AssertIf(len(data) < l.lengthFieldOffset || len(data) > l.maxFrameLength-l.lengthFieldLength, "invalid outgoing frame length %d", len(data))
	body := data[l.lengthFieldOffset:]
	length := int64(len(body)) - int64(l.lengthAdjustment)
	field := packFieldLength(l.byteOrder, l.lengthFieldLength, length)
	header := append(data[:l.lengthFieldOffset:l.lengthFieldOffset], field...)
	ctx.HandleWrite([][]byte{header, body})
}

func unpackFieldLength(byteOrder binary.ByteOrder, fieldLen int, buff []byte) (frameLength int64) {
	switch fieldLen {
	case 1:
		frameLength = int64(buff[0])
	case 2:
		frameLength = int64(byteOrder.Uint16(buff))
	case 4:
		frameLength = int64(byteOrder.Uint32(buff))
	case 8:
		frameLength = int64(byteOrder.Uint64(buff))
	default:
		utils.Assert(fmt.Errorf("should not reach here"))
	}
	return
}

func packFieldLength(byteOrder binary.ByteOrder, fieldLen int, dataLen int64) []byte {
	utils.AssertIf(dataLen < 0 || uint64(dataLen)>>(8*fieldLen) != 0, "length %d does not fit in %d bytes", dataLen, fieldLen)
	lengthBuff := make([]byte, fieldLen)
	switch fieldLen {
	case 1:
		lengthBuff[0] = byte(dataLen)
	case 2:
		byteOrder.PutUint16(lengthBuff, uint16(dataLen))
	case 4:
		byteOrder.PutUint32(lengthBuff, uint32(dataLen))
	case 8:
		byteOrder.PutUint64(lengthBuff, uint64(dataLen))
	default:
		utils.Assert(fmt.Errorf("should not reach here"))
	}
	return lengthBuff
}
