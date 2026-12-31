# Transports

A `transport.Factory` creates outgoing connections and listeners. An `Acceptor` exposes `Addr`, `Accept`, and `Close`. A `Transport` extends `net.Conn` with `Writev`, `Flush`, and `RawTransport`.

## Choose a protocol

Bootstrap defaults to TCP. Select another factory with `netty.WithTransport(factory)`. The factory validates the URL scheme and uses its first supported scheme when you omit one. Addresses can include a hostname such as `localhost:8080`, a bracketed IPv6 address such as `[::1]:8080`, or a WebSocket URL with a path.

| Factory | Schemes | Behavior |
| --- | --- | --- |
| [tcp.New](tcp) | tcp, tcp4, tcp6 | Byte stream. The default dial timeout is five seconds. KeepAlive and NoDelay are enabled by default. |
| [tls.New](tls) | tcp, tcp4, tcp6 | TLS over TCP. Provide a server certificate and configure trusted roots and a server name on the client. |
| [udp.New](udp) | udp, udp4, udp6 | Logical sessions keyed by remote address share one server socket. |
| [kcp.New](kcp) | kcp | Reliable streams over UDP. Match FEC and encryption settings on both peers. |
| [quic.New](quic) | quic | One bidirectional stream per connection. Both TLS configurations need a common protocol in NextProtos. The client must write first to make the stream visible to the server. |
| [websocket.New](websocket) | ws, wss | Each write sends a complete message. Supports HTTP upgrades, routing, and compression. |

The following example belongs in a function that returns an error. Add `WithChildInitializer` to configure the handlers for accepted connections.

```go
opts := *tcp.DefaultOption
opts.ReadBufferSize = 8192
bs := netty.NewBootstrap(netty.WithTransport(tcp.New()))
defer bs.Shutdown()
listener := bs.Listen("127.0.0.1:0", tcp.WithOptions(&opts))
if err := listener.Acquire(); err != nil {
    return err
}
defer listener.Close()
log.Print(listener.Addr())
return listener.Sync()
```

Protocol options replace the full configuration. Copy the defaults before making changes. TCP uses `DefaultOption`. Other built-in protocols use `DefaultOptions`. Pass settings through `WithOptions` to receive configuration errors, including certificate loading failures. Calling `Apply` directly can panic on invalid input.

## Context and buffering

- Options run in order. Pass `transport.WithContext(ctx)` before protocol options because the latter store settings in the context. Canceling ctx closes the associated listener or channel. Bootstrap shutdown also cancels these operations.
- `transport.WithAttachment(v)` sets the initial attachment. Multiple accepted channels can share a listener attachment.
- Use `NewTransport(conn, readSize, writeSize)` on byte streams. A positive size enables buffering in that direction. Call `Flush()` after writing directly to a buffered transport. Channels flush automatically. Direct transport calls to `Writev` may consume the slice headers.
- UDP and WebSocket send each slice in a transport-level `Writev` as a separate message. Use [PacketCodec](../codec/README.md) to combine a header and body into a single packet. On reads, `io.EOF` marks a message boundary. Custom transports can implement `ReadErrorPolicy` to identify terminal errors.
- By default, the UDP server drops datagrams larger than 1,400 bytes, queues up to 16 new sessions, and buffers up to 128 datagrams per session. Full queues drop packets. Close idle sessions in the application. Closing the listener closes the shared socket.
- KCP runs without encryption by default. Provide an explicit key when enabling a cipher. DataShard and ParityShard must both be zero or both be positive, with a combined maximum of 256.

## WebSocket

The transport uses [Gorilla WebSocket](https://pkg.go.dev/github.com/gorilla/websocket). `Options.Apply()` returns a configured copy. `WithOptions` applies it automatically. The URL path supplies the default upgrade route. Use Routers for multiple ServeMux patterns. ServeMux handles ordinary HTTP requests. Invalid or conflicting upgrade patterns cause the listener to return an error.

The default origin policy accepts requests with no Origin and requests whose Origin host matches the request Host. Set `Options.Upgrader.CheckOrigin` to customize this policy. For WSS, supply a TLS configuration or CertFile and KeyFile. Use `NewHTTPUpgrader` to handle upgrades separately.

MaxFrameSize limits the entire incoming message across fragments, including decompressed data. Zero disables the limit. CheckUTF8 validates text across fragments. ReadBufferSize and WriteBufferSize control working buffers. Compression requires negotiation and uses permessage-deflate without context takeover. CompressThreshold sets the minimum message size for compression. Flush is a no-op because each write completes a message.

See the [WebSocket guide](../ws/README.md) for callbacks, examples, and interoperability tests.
