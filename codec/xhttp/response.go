package xhttp

import (
	"fmt"
	"net/http"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

type responseCodec struct {
}

func (*responseCodec) HandleWrite(ctx netty.OutboundContext, message netty.Message) {

	switch r := message.(type) {
	case *http.Response:
		utils.Assert(r.Write(ctx.Channel().Writer()))
	case ResponseWriter:
		utils.Assert(r.Close())
	default:
		utils.Assert(fmt.Errorf("unrecognized type: %T", message))
	}
}
