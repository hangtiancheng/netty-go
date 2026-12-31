# WebSocket clients and servers

The `github.com/hangtiancheng/netty-go/ws` package provides message callbacks. Use the [WebSocket transport](../transport/README.md#websocket) to customize the upgrader or channel pipeline.

## Echo server

```go
package main

import (
    "errors"
    "log"

    "github.com/hangtiancheng/netty-go/ws"
)

func main() {
    server := ws.NewWebsocket(ws.WithMaxFrameSize(1<<20), ws.WithValidUTF8())
    defer server.Close()
    server.OnData = func(c ws.Conn, b []byte) {
        if err := c.Write(b); err != nil {
            log.Print(err)
            _ = c.Close()
        }
    }
    if err := server.Listen("ws://127.0.0.1:9527/ws"); err != nil && !errors.Is(err, ws.ErrServerClosed) {
        log.Print(err)
    }
}
```

Run `make ws-client` to test the server. For an existing HTTP service, register `mux.Handle("/ws", server)` and start the HTTP server in place of calling Listen. To upgrade manually, call `server.UpgradeHTTP(w, r)`. The upgrader normally writes its own handshake error response. Close both the HTTP server and WebSocket instance on shutdown.

See [client.go](../examples/websocket/client/client.go) for the client setup. Register callbacks before calling `client.Open(url)`. Callbacks may run before Open returns, so use the connection passed to the callback. After a successful connection, wait on `<-conn.Context().Done()` for termination.

## Lifecycle

- Set OnOpen, OnData, and OnClose before startup and keep them unchanged while running. Different connections can invoke callbacks concurrently. OnData receives complete messages, including empty ones.
- `Header()` returns request headers on the server and response headers on the client. Use `Request()` for the path and query. `SetUserdata` replaces or clears connection data. Synchronize access to mutable objects yourself.
- `WriteClose(code, reason)` sends a close frame. `Conn.Close()` releases the connection. `Websocket.Close()` closes all listeners and connections owned by the instance. A closed instance cannot restart. Use `var e ws.ClosedError` and `errors.As(err, &e)` to retrieve a peer's close code and reason.
- `SetDeadline`, `SetReadDeadline`, and `SetWriteDeadline` take absolute times. Reconnect after a read timeout because Gorilla cannot resume reading after a failed read.

## Options

| Option                                             | Purpose                                                                                                                                           |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| `WithBinary()`                                     | Switch from text-only to binary-only messages.                                                                                                    |
| `WithEchoMode()`                                   | Accept both text and binary messages. Writes use the latest inbound opcode. Write synchronously inside OnData.                                    |
| `WithValidUTF8()`, `WithMaxFrameSize(n)`           | Validate text and bound the complete incoming message in bytes. Set a positive size limit.                                                        |
| `WithBufferSize(read, write)`, `WithNoDelay(bool)` | Adjust working buffers and TCP NoDelay.                                                                                                           |
| `WithAsyncWrite(n, wait)`                          | Writes are synchronous by default. A positive queue size enables asynchronous writes. A full queue either waits or returns netty.ErrAsyncNoSpace. |
| `WithCompress(level, threshold)`                   | Set the flate compression level and minimum size in bytes.                                                                                        |
| `WithClientHeader(h)`, `WithServerHeader(h)`       | Add handshake request or response headers.                                                                                                        |
| `WithServeMux(mux)`, `WithServeTLS(cfg)`           | Configure regular HTTP routes and TLS.                                                                                                            |
| `WithDialer(d)`, `WithDialTimeout(d)`              | Set the dialer and handshake timeout. DialContext takes precedence when available.                                                                |

## Autobahn interoperability tests

Install the [development tools](../README.md#chat-styles-and-pnpm) with `pnpm install --frozen-lockfile`. The [TypeScript runner](../scripts/autobahn.ts) requires Go and Docker with a Linux engine. Set `AUTOBAHN_IMAGE` to override the default `crossbario/autobahn-testsuite` image.

| Test      | pnpm                   | Make                   |
| --------- | ---------------------- | ---------------------- |
| Go server | `pnpm autobahn:server` | `make autobahn-server` |
| Go client | `pnpm autobahn:client` | `make autobahn-client` |

The server test builds a Linux executable for the Docker engine architecture. The Go server and the [fuzzing client](autobahn/config/fuzzingclient.json) share a network namespace. WS port 3000 and WSS port 3001 stay inside Docker.

The client test publishes the [fuzzing server](autobahn/config/fuzzingserver.json) at 127.0.0.1:9001. The Go client requests the case count and runs each case with a 90-second timeout.

Each run prints its own report directory. The server index is `index.json` and the client index is `clients/index.json`. The reporter exits with a nonzero status for FAILED or UNCLEAN results, empty reports, and read errors. Run `go run ./ws/autobahn/reporter -verbose <index-path>` to inspect results. Use `-http 127.0.0.1:9002` to browse a trusted report directory locally.
