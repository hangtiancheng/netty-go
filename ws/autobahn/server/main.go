package main

import (
	"compress/flate"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"

	"github.com/hangtiancheng/netty-go/internal/localcert"
	"github.com/hangtiancheng/netty-go/ws"
)

func main() {

	server := ws.NewWebsocket(
		ws.WithBufferSize(16*1024, 0),
		ws.WithMaxFrameSize(32*1024*1024),
		ws.WithCompress(flate.BestSpeed, 512),
		ws.WithValidUTF8(), ws.WithEchoMode(),
	)

	server.OnOpen = func(conn ws.Conn) {
		log.Println("onopen = ", conn.RemoteAddr())
	}

	server.OnData = func(conn ws.Conn, data []byte) {
		conn.Write(data)
	}

	server.OnClose = func(conn ws.Conn, err error) {
		log.Println("onerror = ", conn.RemoteAddr(), ", err = ", err)
	}

	mux := &http.ServeMux{}
	mux.HandleFunc("/connect", func(writer http.ResponseWriter, request *http.Request) {
		if _, err := server.UpgradeHTTP(writer, request); nil != err {
			log.Println("UpgradeHTTP: ", err)
		}
	})

	lnTCP, err := net.Listen("tcp", "127.0.0.1:3000")
	if err != nil {
		panic(err)
	}
	go func() {
		log.Println("non-tls server exit:", http.Serve(lnTCP, mux))
	}()

	cert, err := localcert.New()
	if err != nil {
		log.Fatalf("localcert.New failed: %v", err)
	}
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
	}
	lnTLS, err := tls.Listen("tcp", "127.0.0.1:3001", tlsConfig)
	if err != nil {
		panic(err)
	}
	fmt.Println("Autobahn listeners ready")
	log.Println("tls server exit:", http.Serve(lnTLS, mux))
}
