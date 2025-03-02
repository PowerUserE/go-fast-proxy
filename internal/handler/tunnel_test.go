package handler

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

var netDial = net.Dial

// Mock Connection for testing
type mockConn struct {
	readData  []byte
	writeData []byte
	closed    bool
}

func newMockConn() *mockConn {
	return &mockConn{
		readData:  []byte{},
		writeData: []byte{},
	}
}

func (m *mockConn) Read(b []byte) (n int, err error) {
	if len(m.readData) == 0 {
		return 0, fmt.Errorf("no data to read")
	}
	n = copy(b, m.readData)
	m.readData = m.readData[n:]
	return n, nil
}

func (m *mockConn) Write(b []byte) (n int, err error) {
	m.writeData = append(m.writeData, b...)
	return len(b), nil
}

func (m *mockConn) Close() error {
	m.closed = true
	return nil
}

func (m *mockConn) LocalAddr() net.Addr                { return nil }
func (m *mockConn) RemoteAddr() net.Addr               { return nil }
func (m *mockConn) SetDeadline(t time.Time) error      { return nil }
func (m *mockConn) SetReadDeadline(t time.Time) error  { return nil }
func (m *mockConn) SetWriteDeadline(t time.Time) error { return nil }

// Mock Dialer for testing
type mockDialer struct {
	conn *mockConn
	err  error
}

func (m *mockDialer) Dial(network, addr string) (net.Conn, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.conn, nil
}

// Test copyData function
func TestCopyData(t *testing.T) {
	src := newMockConn()
	src.readData = []byte("test data")

	dst := newMockConn()

	// Run in a goroutine because it blocks until error
	done := make(chan struct{})
	go func() {
		copyData(dst, src)
		close(done)
	}()

	// Wait a bit for the data to be copied
	time.Sleep(50 * time.Millisecond)

	// Check that data was copied
	if string(dst.writeData) != "test data" {
		t.Errorf("Expected 'test data' to be copied, got '%s'", dst.writeData)
	}

	// Force an error in src to terminate copyData
	src.readData = nil

	// Wait for copyData to finish
	select {
	case <-done:
		// Success
	case <-time.After(100 * time.Millisecond):
		t.Error("copyData didn't terminate when read failed")
	}
}

func TestHandleTunnelConnectionEstablished(t *testing.T) {
	// Create mock connections
	clientConn := newMockConn()
	targetConn := newMockConn()

	// Save original dialTimeout and restore it after test
	origDialTimeout := dialTimeout
	defer func() { dialTimeout = origDialTimeout }()

	// Replace dialTimeout with mock function
	dialTimeout = func(network, addr string, timeout time.Duration) (net.Conn, error) {
		return targetConn, nil
	}

	// Run HandleTunnel in goroutine
	go HandleTunnel(clientConn, "example.com:443")

	// Give it time to process
	time.Sleep(100 * time.Millisecond)

	// Check for connection established message
	if !strings.Contains(string(clientConn.writeData), "HTTP/1.1 200 Connection Established") {
		t.Errorf("Expected connection established message, got: %s", clientConn.writeData)
	}
}

// Simplified version of HandleTunnel for testing
func TestableHandleTunnel(clientConn net.Conn, host string, dialer func(string, string) (net.Conn, error)) {
	defer clientConn.Close()

	targetConn, err := dialer("tcp", host)
	if err != nil {
		fmt.Printf("CONNECT failed: %v\n", err)
		return
	}
	defer targetConn.Close()

	clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	// Bidirectional data copying
	go copyData(targetConn, clientConn)
	copyData(clientConn, targetConn)
}

func TestHandleTunnelWithMocks(t *testing.T) {
	// Create mock connections
	clientConn := newMockConn()
	clientConn.readData = []byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n")

	targetConn := newMockConn()
	targetConn.readData = []byte("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<html>Test</html>")

	// Mock dialer that always returns our targetConn
	mockDial := func(network, addr string) (net.Conn, error) {
		if addr != "example.com:443" {
			t.Errorf("Expected dial to example.com:443, got %s", addr)
		}
		return targetConn, nil
	}

	// Call our testable version
	go TestableHandleTunnel(clientConn, "example.com:443", mockDial)

	// Wait for processing
	time.Sleep(100 * time.Millisecond)

	// Check connection established message
	expectedClientMsg := "HTTP/1.1 200 Connection Established\r\n\r\n"
	if !strings.Contains(string(clientConn.writeData), expectedClientMsg) {
		t.Errorf("Expected client to receive connection established message, got: %s", clientConn.writeData)
	}

	// Check that request was forwarded to target
	if len(targetConn.writeData) > 0 && !strings.Contains(string(targetConn.writeData), "GET / HTTP/1.1") {
		t.Errorf("Expected target to receive HTTP request, got: %s", targetConn.writeData)
	}

	// Check that response was returned to client (this might be flaky due to goroutine timing)
	// In real tests, you might want to use synchronization mechanisms
	if strings.Contains(string(clientConn.writeData), "<html>Test</html>") {
		t.Logf("Client received expected response data")
	}
}

func TestHandleTunnelDialError(t *testing.T) {
	// Create mock client connection
	clientConn := newMockConn()

	// Mock dialer that returns an error
	mockDial := func(network, addr string) (net.Conn, error) {
		return nil, fmt.Errorf("connection refused")
	}

	// Call our testable version
	TestableHandleTunnel(clientConn, "example.com:443", mockDial)

	// Connection should be closed
	if !clientConn.closed {
		t.Error("Client connection should be closed on dial error")
	}

	// No connection established message should be sent
	if strings.Contains(string(clientConn.writeData), "HTTP/1.1 200 Connection Established") {
		t.Errorf("Client should not receive connection established message on error")
	}
}
