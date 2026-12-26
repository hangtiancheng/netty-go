package xhttp

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
)

type ResponseWriter interface {
	http.ResponseWriter
	http.Flusher
	io.Closer

	Request() *http.Request
}

var bufioWriterPool sync.Pool

// NewResponseWriter creates an HTTP response writer. Flush may be called
// repeatedly. Call Close to finish the response and release
// the buffer. Handler does this automatically.
func NewResponseWriter(request *http.Request, writer io.Writer) ResponseWriter {

	return newResponseWriter(request, writer)
}

func newResponseWriter(request *http.Request, writer io.Writer) *responseWriter {
	var bufWriter *bufio.Writer
	if value := bufioWriterPool.Get(); value != nil {
		bufWriter = value.(*bufio.Writer)
	} else {
		bufWriter = bufio.NewWriterSize(nil, 2048)
	}

	// reset writer
	bufWriter.Reset(writer)

	return &responseWriter{
		request: request,
		writer:  bufWriter,
	}
}

type responseWriter struct {
	request         *http.Request
	writer          *bufio.Writer
	header          http.Header
	wroteHeader     bool
	chunkWriter     io.WriteCloser
	noBody          bool
	length, written int64
	trailers        []string
}

func (r *responseWriter) Request() *http.Request {
	return r.request
}

func (r *responseWriter) Header() http.Header {
	if nil == r.header {
		r.header = make(http.Header)
		r.header.Set("server", "netty-go")
	}
	return r.header
}

func (r *responseWriter) WriteHeader(statusCode int) {
	if r.wroteHeader || r.writer == nil {
		return
	}
	if statusCode < 100 || statusCode > 999 {
		panic(fmt.Sprintf("invalid HTTP status %d", statusCode))
	}
	header := r.Header().Clone()
	if informational(statusCode) {
		header.Del("Content-Length")
		header.Del("Transfer-Encoding")
		r.writeHeader(statusCode, header)
		_ = r.writer.Flush()
		return
	}
	r.wroteHeader = true
	r.noBody = statusCode < 200 || statusCode == http.StatusNoContent || statusCode == http.StatusNotModified
	head := r.request.Method == http.MethodHead
	r.length = -1
	if r.noBody || head {
		header.Del("Transfer-Encoding")
		if statusCode == http.StatusNoContent || statusCode < 200 {
			header.Del("Content-Length")
		}
	} else {
		values := header.Values("Content-Length")
		header.Del("Content-Length")
		if len(values) == 1 {
			value := values[0]
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
				r.length = n
				header.Set("Content-Length", strconv.FormatInt(n, 10))
			}
		}
		chunked := strings.EqualFold(header.Get("Transfer-Encoding"), "chunked")
		header.Del("Transfer-Encoding")
		if !r.request.ProtoAtLeast(1, 1) {
			chunked = false
		}
		if chunked || (r.length < 0 && r.request.ProtoAtLeast(1, 1) && !r.request.Close) {
			header.Del("Content-Length")
			header.Set("Transfer-Encoding", "chunked")
			r.length = -1
			r.chunkWriter = httputil.NewChunkedWriter(r.writer)
			for _, line := range header.Values("Trailer") {
				for _, key := range strings.Split(line, ",") {
					key = http.CanonicalHeaderKey(strings.TrimSpace(key))
					if key == "" || key == "Transfer-Encoding" || key == "Trailer" || key == "Content-Length" {
						continue
					}
					header.Del(key)
					r.trailers = append(r.trailers, key)
				}
			}
		} else if r.length < 0 {
			r.request.Close = true
		}
	}
	if r.request.Close || strings.EqualFold(header.Get("Connection"), "close") {
		header.Set("Connection", "close")
		r.request.Close = true
	}
	r.writeHeader(statusCode, header)
}

func informational(code int) bool {
	return code >= 100 && code < 200 && code != http.StatusSwitchingProtocols
}

func (r *responseWriter) writeHeader(statusCode int, header http.Header) {
	fmt.Fprintf(r.writer, "HTTP/%d.%d %d %s\r\n", r.request.ProtoMajor, r.request.ProtoMinor, statusCode, http.StatusText(statusCode))
	_ = header.Write(r.writer)
	_, _ = r.writer.WriteString("\r\n")
}

func (r *responseWriter) Write(b []byte) (int, error) {
	if r.writer == nil {
		return 0, io.ErrClosedPipe
	}
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	if r.noBody {
		return 0, http.ErrBodyNotAllowed
	}
	if r.request.Method == http.MethodHead {
		return len(b), nil
	}
	if r.chunkWriter != nil {
		return r.chunkWriter.Write(b)
	}
	if r.length >= 0 && int64(len(b)) > r.length-r.written {
		return 0, http.ErrContentLength
	}
	n, err := r.writer.Write(b)
	r.written += int64(n)
	return n, err
}

func (r *responseWriter) Flush() {
	if r.writer == nil {
		return
	}
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	_ = r.writer.Flush()
}

func (r *responseWriter) release() {
	if r.writer != nil {
		r.writer.Reset(nil)
		bufioWriterPool.Put(r.writer)
		r.writer = nil
		r.chunkWriter = nil
	}
}

func (r *responseWriter) Close() (err error) {
	if r.writer == nil {
		return nil
	}
	defer r.release()
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	if r.chunkWriter != nil {
		if err = r.chunkWriter.Close(); err != nil {
			return err
		}
		if len(r.trailers) > 0 {
			trailers := make(http.Header)
			for _, key := range r.trailers {
				trailers[key] = r.Header().Values(key)
			}
			if err = trailers.Write(r.writer); err != nil {
				return err
			}
		}
		_, _ = r.writer.WriteString("\r\n")
	} else if r.length >= 0 && r.written != r.length {
		r.request.Close = true
		if err := r.writer.Flush(); err != nil {
			return err
		}
		return io.ErrUnexpectedEOF
	}
	return r.writer.Flush()
}
