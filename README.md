# netty-go

A Go networking library inspired by [Netty](https://github.com/netty/netty). Each connection has a channel and a bidirectional pipeline. Combine framing, serialization, and application handlers, or use the callback-based WebSocket API.

Requires Go 1.26 or later. The Go package name is `netty`.

```sh
go get github.com/hangtiancheng/netty-go
```

| Guide                                                          | Topics                                        |
| -------------------------------------------------------------- | --------------------------------------------- |
| [Go API](https://pkg.go.dev/github.com/hangtiancheng/netty-go) | Bootstrap, channels, pipelines, and events    |
| [Codecs](codec/README.md)                                      | Framing, text, JSON, and HTTP/1               |
| [Transports](transport/README.md)                              | TCP, TLS, UDP, KCP, QUIC, and WebSocket       |
| [WebSocket](ws/README.md)                                      | Clients, servers, HTTP upgrades, and Autobahn |
| [Examples](examples/README.md)                                 | Commands, addresses, and prerequisites        |

## Run a TCP server

Save this program as `main.go` in a separate directory, such as `examples/upper`. Run `go run .` from that directory.

```go
package main

import (
    "errors"
    "log"
    "strings"

    "github.com/hangtiancheng/netty-go"
    "github.com/hangtiancheng/netty-go/codec/format"
    "github.com/hangtiancheng/netty-go/codec/frame"
)

func main() {
    bs := netty.NewBootstrap(netty.WithChildInitializer(func(ch netty.Channel) {
        ch.Pipeline().AddLast(
            frame.DelimiterCodec(4096, "\n", true),
            format.TextCodec(),
            netty.InboundHandlerFunc(func(ctx netty.InboundContext, m netty.Message) {
                ctx.Write(strings.ToUpper(m.(string)))
            }),
        )
    }))
    defer bs.Shutdown()
    if err := bs.Listen("127.0.0.1:9527").Sync(); err != nil && !errors.Is(err, netty.ErrServerClosed) {
        log.Print(err)
    }
}
```

In another terminal, run `printf 'hello\n' | nc 127.0.0.1 9527`. The server replies with `HELLO`. The frame limit counts bytes, including the newline. Uppercasing can change the encoded length.

## Connection lifecycle

- Use `WithChildInitializer` for accepted connections and `WithClientInitializer` for outgoing connections. Create stateful handlers inside the initializer. Send greetings from `HandleActive` once the pipeline is ready.
- `Listen` registers an address. `Acquire` binds it and `Addr()` returns the bound address. Use `127.0.0.1:0` to let the OS choose a port. Registering the same address twice on one bootstrap returns an error at acquisition. Close a listener explicitly if you only call `Acquire`.
- `Sync` binds, accepts connections, and closes the listener on exit. `Async(fn)` runs the same loop through the executor and passes its final error to the callback. Custom executors must allow read loops and writes to run concurrently.
- `Listener.Close()` stops accepting connections. Transports with shared sockets may also interrupt active sessions. `bs.Shutdown()` cancels the whole bootstrap. Check `errors.Is(err, netty.ErrServerClosed)` to recognize normal listener shutdown.

## Pipelines and writes

Inbound handlers run in insertion order. Outbound handlers run in reverse. Call `ctx.HandleRead(m)` to forward a message, `ctx.Write(m)` to encode it through preceding handlers, or `ch.Write(m)` to start at the pipeline tail. The first inbound handler must consume data or close the channel.

Reads on one channel run in sequence. Writes, timers, callbacks on other channels, and close notifications may overlap. Synchronize shared state. Read and write idle handlers accept intervals of at least one second.

The default asynchronous queue holds 64 writes and waits for space. Use `NewAsyncWriteChannel(n, false)` to return `ErrAsyncNoSpace` when full, or `NewChannel()` for synchronous writes. An asynchronous write succeeds when the queue accepts it. `Write1`, `Writev`, `Writer`, and `ReadFrom` bypass codecs.

`CtxWrite1` and `CtxWritev` bound the wait for queue space or synchronous I/O. Synchronous mode sets and clears the transport write deadline. Avoid changing that deadline concurrently.

`Close(nil)` drains accepted writes. By default, it stops waiting after 30 seconds without a completed batch. An error close allows one second to drain. Unhandled exceptions close the channel at the pipeline tail. Observe the final cause in `HandleInactive`.

## Development

Run commands from the repository root. Building the examples requires only Go. Tests use local loopback connections and dynamic ports.

| Command                        | Purpose                                                               |
| ------------------------------ | --------------------------------------------------------------------- |
| `make` or `make help`          | List commands and aliases                                             |
| `make build` / `make b`        | Compile all packages and examples                                     |
| `make test` / `make t`         | Run the Go tests                                                      |
| `make race` / `make test-race` | Run the race detector with CGO and a matching C compiler              |
| `make fmt` / `make format`     | Format Go files                                                       |
| `make lint`                    | Check formatting and run `go vet`                                     |
| `make verify` / `make tidy`    | Verify dependencies or update module metadata                         |
| `make check` / `make ci`       | Verify modules, lint, build, and test. CI also runs the race detector |
| `make coverage` / `make cover` | Generate `coverage.out` for `go tool cover -html=coverage.out`        |
| `make bench`                   | Run benchmarks with allocation statistics                             |
| `make clean`                   | Remove the coverage profile and retain Autobahn reports               |

Override `GO`, `GOFMT`, `PNPM`, `PKGS`, or `TEST_FLAGS` as needed. For example, `make test PKGS=./codec/... TEST_FLAGS='-count=5 -timeout=60s'` repeats codec tests. Run `make ci` with the default package selection before submitting changes.

## Chat styles and pnpm

The private package provides TypeScript developer tools. Use Node.js 22.18+ and the pnpm version pinned in `package.json`, with Make and a POSIX shell.

```sh
pnpm install --frozen-lockfile
pnpm start
```

Open [the chat example](http://127.0.0.1:8080/). Use `pnpm dev` as a start alias. The browser loads Tailwind CSS from jsDelivr. Edit `examples/chat_server/index.html` and restart the server to embed the updated page.

- `pnpm build` compiles all Go packages.
- `pnpm test`, `pnpm test:race`, `pnpm coverage`, `pnpm lint`, `pnpm format`, and `pnpm fmt` wrap the corresponding Make targets. Lint also checks TypeScript.
- `pnpm check` and `pnpm run ci` add TypeScript verification to the corresponding Go checks.

Node runs the scripts in [scripts](scripts) directly using native TypeScript support. Run `pnpm typecheck` to check them without emitting JavaScript. The [Autobahn guide](ws/README.md#autobahn-interoperability-tests) covers the optional Docker tests.

## API changes

Custom listeners and acceptors must implement `Addr() net.Addr`. The HTTP response writer exposes `Close()`. Fixed-length, delimiter, and length-field codecs validate outgoing frames. See [framing rules](codec/README.md) for nonzero offsets. The Redis example uses the spelling `Bulk` throughout.

## License

See the [MIT license](LICENSE). Some source files carry additional copyright and license notices. Preserve those notices when redistributing the files.
