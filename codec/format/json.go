package format

import (
	"encoding/json"
	"io"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/codec"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

// JSONCodec create a json codec
func JSONCodec(useNumber bool, disAllowUnknownFields bool) codec.Codec {
	return &jsonCodec{
		useNumber:             useNumber,
		disAllowUnknownFields: disAllowUnknownFields,
	}
}

type jsonCodec struct {
	useNumber             bool
	disAllowUnknownFields bool
}

func (*jsonCodec) CodecName() string {
	return "json-codec"
}

func (j *jsonCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {

	// new json decoder from reader
	jsonDecoder := json.NewDecoder(utils.MustToReader(message))

	// UseNumber causes the Decoder to unmarshal a number into an any as a
	// Number instead of as a float64.
	if j.useNumber {
		jsonDecoder.UseNumber()
	}

	// DisallowUnknownFields causes the Decoder to return an error when the destination
	// is a struct and the input contains object keys which do not match any
	// non-ignored, exported fields in the destination.
	if j.disAllowUnknownFields {
		jsonDecoder.DisallowUnknownFields()
	}

	for {
		var object map[string]any
		utils.Assert(jsonDecoder.Decode(&object))
		ctx.HandleRead(object)
		if ch := ctx.Channel(); ch != nil && !ch.IsActive() {
			return
		}
		if !hasBufferedJSON(jsonDecoder) {
			return
		}
	}
}

// A decoder can read into the next object. Reuse it for that object, but
// never block waiting for more bytes after a complete value and whitespace.
func hasBufferedJSON(decoder *json.Decoder) bool {
	r := utils.NewByteReader(decoder.Buffered())
	for {
		b, err := r.ReadByte()
		if err == io.EOF {
			return false
		}
		utils.Assert(err)
		switch b {
		case ' ', '\t', '\r', '\n':
		default:
			return true
		}
	}
}

func (j *jsonCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {
	// marshal object to json bytes
	data := utils.AssertBytes(json.Marshal(message))
	// post json
	ctx.HandleWrite(data)
}
