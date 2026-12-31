package xhttp

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"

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
			if strings.EqualFold(request.Header.Get("Expect"), "100-continue") && request.ProtoAtLeast(1, 1) && request.ContentLength != 0 {
				_, err := io.WriteString(ctx.Channel().Writer(), "HTTP/1.1 100 Continue\r\n\r\n")
				utils.Assert(err)
			}
			requestCtx, cancel := context.WithCancel(ctx.Channel().Context())
			request = request.WithContext(requestCtx)
			request.RemoteAddr = ctx.Channel().RemoteAddr()
			body := request.Body
			func() {
				defer cancel()
				defer func() {
					if request.MultipartForm != nil {
						_ = request.MultipartForm.RemoveAll()
					}
				}()
				ctx.HandleRead(request)
			}()
			if !ctx.Channel().IsActive() {
				return
			}
			// Drain unread request data before parsing the next request.
			if !request.Close {
				utils.Assert(body.Close())
			}
			// Close indicates whether to close the connection after
			// replying to this request
			if request.Close {
				ctx.Close(nil)
				return
			}
		}
	default:
		ctx.HandleRead(message)
	}
}
