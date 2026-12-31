package main

import (
	"compress/flate"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/hangtiancheng/netty-go/ws"
)

const endpoint = "ws://127.0.0.1:9001"

func main() {
	count := make(chan string, 1)
	if err := run("/getCaseCount", func(_ ws.Conn, b []byte) {
		select {
		case count <- string(b):
		default:
		}
	}); err != nil {
		log.Fatal(err)
	}
	select {
	case value := <-count:
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			log.Fatalf("invalid case count %q", value)
		}
		for i := 1; i <= n; i++ {
			path := fmt.Sprintf("/runCase?case=%d&agent=netty-go-client", i)
			if err := run(path, func(c ws.Conn, b []byte) { _ = c.Write(b) }); err != nil {
				log.Fatal(err)
			}
		}
	default:
		log.Fatal("server returned no case count")
	}
	if err := run("/updateReports?agent=netty-go-client", nil); err != nil {
		log.Fatal(err)
	}
}

func run(path string, onData ws.OnDataFunc) error {
	client := ws.NewWebsocket(ws.WithBufferSize(16<<10, 0), ws.WithMaxFrameSize(32<<20),
		ws.WithCompress(flate.BestSpeed, 512), ws.WithValidUTF8(), ws.WithEchoMode(), ws.WithDialTimeout(5*time.Second))
	defer client.Close()
	client.OnData = onData
	conn, err := client.Open(endpoint + path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	select {
	case <-conn.Context().Done():
		return nil
	case <-time.After(90 * time.Second):
		return fmt.Errorf("%s timed out", path)
	}
}
