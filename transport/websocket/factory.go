// Package websocket adapts Gorilla WebSocket connections to message-oriented transports.
package websocket

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hangtiancheng/netty-go/transport"
)

// New websocket transport factory
func New() transport.Factory {
	return new(websocketFactory)
}

type websocketFactory struct{}

func (*websocketFactory) Schemes() transport.Schemes {
	return transport.Schemes{"ws", "wss"}
}

func (w *websocketFactory) Connect(options *transport.Options) (transport.Transport, error) {

	if err := w.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	wsOptions := FromContext(options.Context, DefaultOptions)

	wsDialer := wsOptions.Dialer // copy dialer

	u := options.Address
	conn, response, err := wsDialer.DialContext(options.Context, u.String(), wsOptions.RequestHeader)
	if nil != err {
		return nil, err
	}

	request := &http.Request{
		Method:     http.MethodGet,
		URL:        u,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     response.Header,
		Body:       http.NoBody,
		Host:       u.Host,
		RemoteAddr: conn.RemoteAddr().String(),
		RequestURI: u.RequestURI(),
	}

	tt, err := newWebsocketTransport(conn, wsOptions, request)
	if nil != err {
		_ = conn.Close()
		return nil, err
	}
	return tt, nil
}

func (w *websocketFactory) Listen(options *transport.Options) (transport.Acceptor, error) {

	if err := w.Schemes().FixScheme(options.Address); nil != err {
		return nil, err
	}

	wsOptions := FromContext(options.Context, DefaultOptions)
	// websocket acceptor backlog size
	backlog := wsOptions.Backlog
	if backlog < 64 {
		backlog = 64
	}

	wa := &wsAcceptor{
		wsOptions: wsOptions,
		incoming:  make(chan acceptEvent, backlog),

		closedSignal: make(chan struct{}),
	}

	var routers = []string{options.Address.Path}
	if len(wa.wsOptions.Routers) > 0 {
		routers = wa.wsOptions.Routers
	}

	// Keep upgrades local to this listener. The caller's mux may be reused
	// by multiple servers and must not retain a closed acceptor.
	routes, err := wa.routes(routers)
	if err != nil {
		return nil, err
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A catch-all upgrade route must not capture ordinary HTTP
		// requests. ServeHTTP on the original mux also sets PathValue.
		if websocket.IsWebSocketUpgrade(r) {
			_, upgradePattern := routes.Handler(r)
			_, httpPattern := wsOptions.ServeMux.Handler(r)
			if upgradePattern != "" && !preferHTTP(httpPattern, upgradePattern) {
				routes.ServeHTTP(w, r)
				return
			}
		}
		wsOptions.ServeMux.ServeHTTP(w, r)
	})

	listen, err := net.Listen("tcp", options.Address.Host)
	if err != nil {
		return nil, err
	}
	wa.addr = listen.Addr()
	wa.httpServer = &http.Server{Addr: listen.Addr().String(), ReadHeaderTimeout: 10 * time.Second, Handler: handler, TLSConfig: wsOptions.TLS}
	ready := &readyListener{Listener: listen, ready: make(chan struct{})}
	failed := make(chan error, 1)
	go func() {
		var err error
		if options.Address.Scheme == "wss" {
			err = wa.httpServer.ServeTLS(ready, "", "")
		} else {
			err = wa.httpServer.Serve(ready)
		}
		failed <- err
		_ = wa.Close()
	}()
	select {
	case err := <-failed:
		_ = listen.Close()
		return nil, err
	case <-ready.ready:
		return wa, nil
	}
}

// Both patterns already match the request. Preserve the more specific
// handler across the isolated muxes. Equal paths may serve both protocols.
func preferHTTP(regular, upgrade string) bool {
	if regular == "" {
		return false
	}
	qualifier, path, _ := strings.Cut(regular, "/")
	wsQualifier, wsPath, _ := strings.Cut(upgrade, "/")
	// A host-qualified pattern takes precedence over a hostless one.
	host := func(prefix string) bool {
		return prefix != "" && !strings.HasSuffix(prefix, " ") && !strings.HasSuffix(prefix, "\t")
	}
	if host(qualifier) != host(wsQualifier) {
		return host(qualifier)
	}
	for {
		seg, rest, more := strings.Cut(path, "/")
		wsSeg, wsRest, wsMore := strings.Cut(wsPath, "/")
		if a, b := segmentRank(seg), segmentRank(wsSeg); a != b {
			return a > b
		}
		if !more || !wsMore {
			return qualifier != "" && wsQualifier == ""
		}
		path, wsPath = rest, wsRest
	}
}

func segmentRank(segment string) int {
	switch {
	case segment == "" || strings.HasSuffix(segment, "...}"):
		return 0 // subtree
	case strings.HasPrefix(segment, "{") && segment != "{$}":
		return 1
	default:
		return 2 // literal or exact end
	}
}

// ServeTLS can fail during setup, before reaching the first Accept.
type readyListener struct {
	net.Listener
	ready chan struct{}
	once  sync.Once
}

func (l *readyListener) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.ready) })
	return l.Listener.Accept()
}

type acceptEvent struct {
	conn    *websocket.Conn
	request *http.Request
}

type wsAcceptor struct {
	addr         net.Addr
	httpServer   *http.Server
	incoming     chan acceptEvent
	closedSignal chan struct{}
	wsOptions    *Options
	once         sync.Once
	enqueueMu    sync.RWMutex
}

func (w *wsAcceptor) routes(patterns []string) (mux *http.ServeMux, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("invalid WebSocket route: %v", e)
		}
	}()
	mux = http.NewServeMux()
	for _, pattern := range patterns {
		mux.HandleFunc(pattern, w.upgradeHTTP)
	}
	return mux, nil
}

func (w *wsAcceptor) upgradeHTTP(writer http.ResponseWriter, request *http.Request) {

	conn, err := w.wsOptions.Upgrader.Upgrade(writer, request, w.wsOptions.ResponseHeader)
	if nil != err {
		if nil != conn {
			_ = conn.Close()
		}
		return
	}

	w.enqueueMu.RLock()
	defer w.enqueueMu.RUnlock()
	select {
	case <-w.closedSignal:
		_ = conn.Close()
		return
	default:
	}
	select {
	case <-w.closedSignal:
		_ = conn.Close()
	case w.incoming <- acceptEvent{conn: conn, request: request}:
	default:
		_ = conn.Close()
	}
}

func (w *wsAcceptor) Accept() (transport.Transport, error) {
	select {
	case ev := <-w.incoming:
		select {
		case <-w.closedSignal:
			_ = ev.conn.Close()
			return nil, net.ErrClosed
		default:
		}
		tt, err := newWebsocketTransport(ev.conn, w.wsOptions, ev.request)
		if err != nil {
			_ = ev.conn.Close()
			return nil, err
		}
		return tt, nil
	case <-w.closedSignal:
		return nil, net.ErrClosed
	}
}

func (w *wsAcceptor) Close() (err error) {
	w.once.Do(func() {
		close(w.closedSignal)
		err = w.httpServer.Close()
		// http.Server no longer owns upgraded sockets. Wait for in-flight
		// enqueues and release any connections that nobody accepted.
		w.enqueueMu.Lock()
		defer w.enqueueMu.Unlock()
		for {
			select {
			case ev := <-w.incoming:
				_ = ev.conn.Close()
			default:
				return
			}
		}
	})
	return
}

func (a *wsAcceptor) Addr() net.Addr { return a.addr }
