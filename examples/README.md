# Running the examples

Use Go 1.26 or later and run the commands from the repository root. Each Make target also works as `go run ./examples/<directory>`. Servers bind to loopback by default. Stop a server with Ctrl+C before starting another on the same port.

| Command          | Directory                                      | How to verify                                                                                                                  |
| ---------------- | ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `make tcp`       | [tcp_server](tcp_server)                       | The server listens on 127.0.0.1:6565 and starts a client. Both print greetings framed with a two-byte little-endian length.    |
| `make chat`      | [chat_server](chat_server)                     | Open [the chat room](http://127.0.0.1:8080/) in two windows and send a message.                                                |
| `make files`     | [file_server](file_server)                     | Browse [the examples directory](http://127.0.0.1:8080/). To change the root, run `go run ./examples/file_server -dir ./codec`. |
| `make https`     | [https_server](https_server)                   | Run `curl -k https://127.0.0.1:8443/` and expect `Hello, netty-go!`.                                                           |
| `make redis`     | [redis_cli](redis_cli/README.md)               | Start a local Redis instance and enter PING.                                                                                   |
| `make ws-server` | [websocket/server](websocket/server)           | Echo text at ws://127.0.0.1:9527/ws.                                                                                           |
| `make ws-http`   | [websocket/http_server](websocket/http_server) | Upgrade HTTP requests on the same address. Run either this server or ws-server.                                                |
| `make ws-client` | [websocket/client](websocket/client)           | Connect to either server from another terminal and print the reply to hello world.                                             |
| `make ws-echo`   | [websocket/echo](websocket/echo)               | Run a standalone text echo server at ws://127.0.0.1:8000/.                                                                     |

The HTTPS server generates a temporary self-signed certificate on each start. It lasts about a day. Use the curl `-k` flag only for this local demo. Deploy with your own certificate and trust configuration.

## Test the chat room on a phone

On a trusted local network, run `go run ./examples/chat_server -addr 0.0.0.0:8080`. Open `http://<computer-lan-ip>:8080/` on the phone. The page connects to `/chat` on the same host and port. An HTTPS reverse proxy must also support WebSocket upgrades on that path.

Send a JSON object such as `{"name":"Rob","message":"Hello"}`. The server broadcasts nonempty nicknames and messages with a server-assigned connection ID. Nicknames may contain up to 24 characters and messages up to 2,000. Each incoming WebSocket message is limited to 16 KiB. The page retains the latest 200 messages. Clearing the chat affects only the current window. The example has no authentication or persistent history.

The browser loads Tailwind CSS from jsDelivr. Edit [index.html](chat_server/index.html) and restart the Go server to embed the updated page. No local CSS build is needed.
