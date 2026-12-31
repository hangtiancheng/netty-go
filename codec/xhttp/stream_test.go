package xhttp

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hangtiancheng/netty-go"
)

type readContext struct {
	ch netty.Channel
	netty.InboundContext
	read func(netty.Message)
}

func (c readContext) HandleRead(m netty.Message) { c.read(m) }

func TestConsecutiveResponses(t *testing.T) {
	const header = "HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\n"
	r := strings.NewReader(header + "one" + header + "two")
	codec := ClientCodec()
	var got []string
	codec.HandleRead(readContext{read: func(m netty.Message) {
		data, err := io.ReadAll(m.(*http.Response).Body)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(data))
	}}, r)
	if strings.Join(got, ",") != "one,two" {
		t.Fatalf("responses: %q", got)
	}
}

func TestStreamingResponse(t *testing.T) {
	var buf bytes.Buffer
	req := httptest.NewRequest("GET", "/", nil)
	w := NewResponseWriter(req, &buf)
	w.Header().Set("Transfer-Encoding", "chunked")
	w.WriteHeader(http.StatusNotFound)
	for _, s := range []string{"one", "two"} {
		if _, err := io.WriteString(w, s); err != nil {
			t.Fatal(err)
		}
		w.Flush()
		if !strings.Contains(buf.String(), s) {
			t.Fatal("Flush did not send data")
		}
	}
	for range 2 {
		if err := w.(io.Closer).Close(); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := http.ReadResponse(bufio.NewReader(&buf), req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "onetwo" || resp.Status != "404 Not Found" {
		t.Fatalf("%s: %q, %v", resp.Status, body, err)
	}
}

type testChannel struct {
	netty.Channel
	Buffer bytes.Buffer
}

func (c *testChannel) Writer() io.Writer { return &c.Buffer }

type writeContext struct {
	netty.OutboundContext
	ch netty.Channel
}

func (c writeContext) Channel() netty.Channel { return c.ch }
func (c readContext) Channel() netty.Channel  { return c.ch }

func TestClientHeadThenGet(t *testing.T) {
	c := ClientCodec()
	ch := new(testChannel)
	for _, method := range []string{"HEAD", "GET"} {
		req, err := http.NewRequest(method, "http://example.com/", nil)
		if err != nil {
			t.Fatal(err)
		}
		c.HandleWrite(writeContext{ch: ch}, req)
	}
	r := strings.NewReader("HTTP/1.1 103 Early Hints\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\ntwo")
	var got []string
	c.HandleRead(readContext{ch: ch, read: func(m netty.Message) {
		resp := m.(*http.Response)
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.Request == nil {
			t.Fatal("response missing request")
		}
		got = append(got, resp.Request.Method+"="+string(body))
	}}, r)
	if strings.Join(got, ",") != "HEAD=,HEAD=,GET=two" {
		t.Fatalf("responses %q", got)
	}
}

func TestInformationalThenFinalResponse(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	var buf bytes.Buffer
	w := newResponseWriter(req, &buf)
	w.WriteHeader(http.StatusEarlyHints)
	if !strings.HasPrefix(buf.String(), "HTTP/1.1 103 ") {
		t.Fatal("early hints not flushed")
	}
	w.WriteHeader(http.StatusCreated)
	if _, err := w.Write([]byte("body")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(&buf)
	for _, status := range []int{103, 201} {
		resp, err := http.ReadResponse(r, req)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("response %v %v", resp, err)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil || status == 201 && string(data) != "body" {
			t.Fatalf("body %q %v", data, err)
		}
	}
}

func TestCallerBufferedWriter(t *testing.T) {
	var buf bytes.Buffer
	outer := bufio.NewWriter(&buf)
	w := newResponseWriter(httptest.NewRequest("GET", "/", nil), outer)
	if w.writer == outer {
		t.Fatal("borrowed caller's buffer for pooling")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := outer.Flush(); err != nil || !strings.HasPrefix(buf.String(), "HTTP/1.1 200 ") {
		t.Fatalf("output %q %v", buf.String(), err)
	}
}

func TestShortResponse(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	w := NewResponseWriter(req, io.Discard)
	w.Header().Set("Content-Length", "4")
	_, _ = w.Write([]byte("abc"))
	if err := w.Close(); err != io.ErrUnexpectedEOF || !req.Close {
		t.Fatalf("close %v, reusable %v", err, !req.Close)
	}
}
