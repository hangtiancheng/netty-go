package xhttp

import (
	"bufio"
	"fmt"
	"io"
	"net/http"

	"github.com/hangtiancheng/netty-go"
	"github.com/hangtiancheng/netty-go/internal/utils"
)

type requestCodec struct {
}

func (*requestCodec) HandleRead(ctx netty.InboundContext, message netty.Message) {

	switch r := message.(type) {
	case io.Reader:
		bufReader := bufio.NewReader(r)
		for {
			request, err := http.ReadRequest(bufReader)
			utils.Assert(err)
			request = request.WithContext(ctx.Channel().Context())
			request.RemoteAddr = ctx.Channel().RemoteAddr()
			body := request.Body
			ctx.HandleRead(request)
			// Drain unread request data before parsing the next request.
			if !request.Close {
				utils.Assert(body.Close())
			}
			// Close indicates whether to close the connection after
			// replying to this request
			if request.Close {
				ctx.Close(fmt.Errorf("request mark closed"))
				return
			}
		}
	default:
		ctx.HandleRead(message)
	}
}
