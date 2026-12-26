package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestChatServer(t *testing.T) {
	bs, listener := newChatServer("127.0.0.1:0")
	defer bs.Shutdown()
	if err := listener.Acquire(); err != nil {
		t.Fatal(err)
	}
	listener.Async(nil)
	host := listener.Addr().String()
	client := http.Client{Timeout: 3 * time.Second}
	for path, want := range map[string][]byte{"/": indexHTML, "/chat.css": chatCSS} {
		response, err := client.Get("http://" + host + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || len(body) == 0 || !bytes.Equal(body, want) {
			t.Fatalf("%s: %s %v", path, response.Status, err)
		}
	}
	dial := func() *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial("ws://"+host+"/chat", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		return c
	}
	first := dial()
	send := func(c *websocket.Conn, name, message string) {
		if err := c.WriteJSON(map[string]any{"name": name, "message": message, "id": -1, "extra": true}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(c *websocket.Conn, want string) float64 {
		var m map[string]any
		if err := c.ReadJSON(&m); err != nil {
			t.Fatal(err)
		}
		id, ok := m["id"].(float64)
		if !ok || id <= 0 || len(m) != 3 || m["name"] != "Guest" || m["message"] != want {
			t.Fatalf("unexpected broadcast %v", m)
		}
		return id
	}
	send(first, " ", "empty")
	send(first, strings.Repeat("\u2605", 25), "oversize")
	send(first, "Guest", strings.Repeat("x", 2001))
	send(first, " Guest ", " ready ")
	firstID := read(first, "ready")
	second := dial()
	send(second, "Guest", "hello")
	if id := read(first, "hello"); id == firstID || id != read(second, "hello") {
		t.Fatal("sender identity mismatch")
	}
}
