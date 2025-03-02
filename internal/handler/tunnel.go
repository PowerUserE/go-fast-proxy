// internal/handler/tunnel.go
package handler

import (
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"time"
)

const bufferSize = 4096

// Create a variable that can be replaced in tests
var dialTimeout = net.DialTimeout

func HandleTunnel(clientConn net.Conn, host string) {
	defer clientConn.Close()

	// Use the variable instead of calling net.DialTimeout directly
	targetConn, err := dialTimeout("tcp", host, 10*time.Second)
	if err != nil {
		fmt.Printf("CONNECT failed: %v\n", err)
		return
	}
	defer targetConn.Close()

	// Establish TLS if needed
	if strings.HasPrefix(host, "https:") {
		targetConn = tls.Client(targetConn, &tls.Config{InsecureSkipVerify: true})
	}

	clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	// Bidirectional data copying
	go copyData(targetConn, clientConn)
	copyData(clientConn, targetConn)
}

func copyData(dst net.Conn, src net.Conn) {
	defer dst.Close()
	buf := make([]byte, bufferSize)
	for {
		n, err := src.Read(buf)
		if err != nil {
			return
		}
		_, err = dst.Write(buf[:n])
		if err != nil {
			return
		}
	}
}
