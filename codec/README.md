# Codecs and message boundaries

Add handlers in this order with `Pipeline.AddLast` — framing, format conversion, then application logic. Writes follow the reverse order. Use `codec.Combine(name, inbound, outbound)` when the two directions need different handlers.

## Framing

| Constructor | Wire format and limits |
| --- | --- |
| `frame.DelimiterCodec(max, sep, strip)` | Reads through the complete separator and optionally strips it. Writes always append one separator. The limit includes the separator. |
| `frame.FixedLengthCodec(n)` | Each frame is exactly n bytes. Truncated reads and writes of the wrong size raise exceptions. |
| `frame.VariableLengthCodec(n)` | Reads up to n bytes at a time and forwards writes unchanged. A read may contain only part of an application message. |
| `frame.VarintLengthFieldCodec(max)` | An unsigned varint prefixes each payload. The limit applies to the payload only. |
| `frame.LengthFieldCodec(order, max, offset, width, adjust, strip)` | The fixed-width length field occupies 1, 2, 4, or 8 bytes. The limit includes the entire frame. |
| `frame.LengthFieldPrepender(order, width, adjust, includeWidth)` | Outbound only. Adds adjust to the payload length and optionally includes the field width. |
| `frame.PacketCodec(size)` | Reads to a message boundary and combines outgoing buffers into one packet. Size sets initial capacity. Configure the message limit on the transport. |

The length-field decoder computes the total frame size as `offset + width + field + adjust`, then skips the first `strip` bytes. For writes, supply exactly `offset` prefix bytes followed by the payload. The encoder inserts the field between them and sets its value to the payload length minus `adjust`.

For example, `LengthFieldCodec(binary.BigEndian, 8, 1, 1, -2, 2)` encodes `Xabc` as the bytes `58 05 61 62 63`. Decoding strips the first two bytes and delivers `abc`.

Stream connections need explicit framing. For UDP and WebSocket, start with PacketCodec before adding other codecs. On these transports, `io.EOF` marks the end of one message. After a framing error, continue reading only if the next frame boundary is known.

## Formats

`format.TextCodec()` converts a complete frame to a string and writes strings through a reader.

`format.JSONCodec(useNumber, disallowUnknownFields)` decodes JSON objects into `map[string]any` and supports consecutive objects within one frame. Enable useNumber to retain numbers as `json.Number`. Maps have no fixed field set, so disallowUnknownFields cannot enforce an application schema. For strict validation, decode into a struct in a custom handler. Outbound messages use `json.Marshal`.

## HTTP/1

- On the server, use `ch.Pipeline().AddLast(xhttp.ServerCodec(), xhttp.Handler(mux))`. Read the request body and finish the response before returning. The codec cancels the request context and removes temporary multipart files when the handler returns.
- On the client, add `xhttp.ClientCodec()`, write a `*http.Request`, and read the `*http.Response` in your inbound handler. Responses match requests in wire order. Handlers also receive informational responses. The codec closes the body after the callback.
- Use `xhttp.NewResponseWriter(req, writer)` for standalone responses. Call `Flush()` to stream data and check the final error from `Close()`. Writing fewer bytes than the declared Content-Length returns `io.ErrUnexpectedEOF`.
- The adapter supports HTTP/1 examples. It lacks HTTP/2, Hijacker, and complete server resource limits. Set connection deadlines and enforce header and body limits before serving external traffic. For WebSocket upgrades, use [ws](../ws/README.md) with the standard HTTP server.
