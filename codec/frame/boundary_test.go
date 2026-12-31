package frame

import (
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

func TestCompleteFrames(t *testing.T) {
	for _, tc := range []struct {
		codec  netty.CodecHandler
		prefix string
	}{
		{FixedLengthCodec(3), ""},
		{VarintLengthFieldCodec(8), "\x03"},
		{LengthFieldCodec(binary.BigEndian, 8, 1, 1, 0, 2), "x\x03"},
	} {
		t.Run(tc.codec.CodecName(), func(t *testing.T) {
			r := strings.NewReader(tc.prefix + "abc" + tc.prefix + "def")
			tc.codec.HandleRead(MockHandlerContext{MockHandleRead: func(m netty.Message) {
				first := make([]byte, 1)
				if _, err := io.ReadFull(utils.MustToReader(m), first); err != nil || string(first) != "a" {
					t.Fatalf("first byte: %q, %v", first, err)
				}
			}}, r)
			tc.codec.HandleRead(MockHandlerContext{MockHandleRead: func(m netty.Message) {
				if got := string(utils.MustToBytes(m)); got != "def" {
					t.Errorf("next frame: %q", got)
				}
			}}, r)
			defer func() {
				if err, ok := recover().(error); !ok || !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("truncated frame: %v", err)
				}
			}()
			tc.codec.HandleRead(MockHandlerContext{MockHandleRead: func(netty.Message) { t.Error("delivered incomplete frame") }}, tc.prefix+"ab")
		})
	}
}

func TestLengthFieldRejectsOverflow(t *testing.T) {
	for _, size := range []int{1, 2, 4, 8} {
		for _, adjust := range []int{-2, int(^uint(0) >> 1)} {
			if adjust > 0 && ^uint(0)>>32 == 0 && size >= 4 {
				continue
			}
			t.Run("adjusted", func(t *testing.T) {
				defer func() {
					if recover() == nil {
						t.Error("invalid length accepted")
					}
				}()
				LengthFieldPrepender(binary.BigEndian, size, adjust, false).HandleWrite(MockHandlerContext{}, "x")
			})
		}
	}
	for _, size := range []int{1, 2} {
		t.Run("overflow", func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("length wrapped")
				}
			}()
			LengthFieldPrepender(binary.BigEndian, size, 0, false).HandleWrite(MockHandlerContext{}, make([]byte, 1<<(8*size)))
		})
	}
}

func TestFinalByteWithEOF(t *testing.T) {
	for _, tc := range []struct {
		codec netty.CodecHandler
		input string
	}{
		{DelimiterCodec(8, "\n", true), "abc\n"},
		{VariableLengthCodec(8), "abc"},
	} {
		t.Run(tc.codec.CodecName(), func(t *testing.T) {
			tc.codec.HandleRead(MockHandlerContext{MockHandleRead: func(m netty.Message) {
				if got := string(utils.MustToBytes(m)); got != "abc" {
					t.Fatalf("read %q", got)
				}
			}}, iotest.DataErrReader(strings.NewReader(tc.input)))
		})
	}
}

func TestPacketWriteKeepsFrameTogether(t *testing.T) {
	packet := PacketCodec(16)
	out := MockHandlerContext{MockHandleWrite: func(m netty.Message) {
		b, ok := m.([]byte)
		if !ok || string(b) != "\x03abc" {
			t.Fatalf("expected one packet, got %T %v", m, m)
		}
	}}
	VarintLengthFieldCodec(16).HandleWrite(MockHandlerContext{MockHandleWrite: func(m netty.Message) {
		packet.HandleWrite(out, m)
	}}, "abc")
}

func TestRetainedRead(t *testing.T) {
	for _, c := range []netty.CodecHandler{PacketCodec(8), VariableLengthCodec(8)} {
		t.Run(c.CodecName(), func(t *testing.T) {
			var first netty.Message
			c.HandleRead(MockHandlerContext{MockHandleRead: func(m netty.Message) { first = m }}, "abc")
			c.HandleRead(MockHandlerContext{}, "xyz")
			if got := string(utils.MustToBytes(first)); got != "abc" {
				t.Fatalf("previous message overwritten: %q", got)
			}
		})
	}
}

func TestOutboundLimits(t *testing.T) {
	for _, c := range []netty.CodecHandler{DelimiterCodec(4, "\r\n", true), FixedLengthCodec(2), LengthFieldCodec(binary.BigEndian, 4, 0, 2, 0, 2)} {
		t.Run(c.CodecName(), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("oversize write accepted")
				}
			}()
			c.HandleWrite(MockHandlerContext{}, "abc")
		})
	}
	c := LengthFieldCodec(binary.BigEndian, 8, 1, 1, -2, 2)
	var wire []byte
	c.HandleWrite(MockHandlerContext{MockHandleWrite: func(m netty.Message) { wire = utils.MustToBytes(m) }}, "Xabc")
	if string(wire) != "X\x05abc" {
		t.Fatalf("%q", wire)
	}
	c.HandleRead(MockHandlerContext{MockHandleRead: func(m netty.Message) {
		if string(utils.MustToBytes(m)) != "abc" {
			t.Fatal("round trip failed")
		}
	}}, wire)
}
