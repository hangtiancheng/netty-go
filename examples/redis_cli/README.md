# Redis console

This example connects to Redis over TCP at `127.0.0.1:6379`. Use a dedicated local test instance. From the repository root, run `go run ./examples/redis_cli` or `make redis`.

```text
127.0.0.1:6379>PING
PONG
127.0.0.1:6379>SET netty-go:demo hello
OK
127.0.0.1:6379>GET netty-go:demo
hello
127.0.0.1:6379>DEL netty-go:demo
1
127.0.0.1:6379>exit
```

Enter `help` for a hint. Enter `exit` or close standard input to quit. The console splits commands on whitespace and waits for one reply at a time. It does not support empty arguments, quoted strings, arguments containing spaces, subscription streams, TLS, or RESP3.

The [resp package](resp) implements RESP2. The console builds arguments with `BulkString` and encodes the command array with `EncodeMulti`. The decoder distinguishes null values from empty arrays and checks CRLF termination, integer ranges, bulk lengths, and nesting depth. The console prints a summary of array elements.

Run `go test ./examples/redis_cli/resp` to test the protocol independently of a Redis server.
