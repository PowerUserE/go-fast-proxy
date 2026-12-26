// Package handler implements the forward proxy: plain HTTP requests are
// forwarded (and sometimes cached), CONNECT requests are tunnelled untouched.
package handler

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"syscall"
	"time"

	"github.com/PowerUserE/go-fast-proxy/console"
	"github.com/PowerUserE/go-fast-proxy/internal/blocklist"
	"github.com/PowerUserE/go-fast-proxy/internal/cache"
)

// Proxy is the http.Handler for proxy clients.
type Proxy struct {
	cache     *cache.LRUCache
	adminPort uint16
	dialer    net.Dialer
	transport *http.Transport
}

// New returns a proxy that stores responses in c and refuses to connect to
// adminPort on this machine.
func New(c *cache.LRUCache, adminPort uint16) *Proxy {
	p := &Proxy{cache: c, adminPort: adminPort}
	p.dialer = net.Dialer{Timeout: 10 * time.Second, Control: p.refuseAdmin}
	// Proxy is left nil on purpose: honouring $http_proxy could loop back here.
	p.transport = &http.Transport{
		DialContext:           p.dialer.DialContext,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   100,
		DisableCompression:    true, // pass bodies through as the origin sent them
	}
	return p
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	isConnect := r.Method == http.MethodConnect
	if !isConnect && (r.URL.Scheme != "http" || r.URL.Host == "") {
		http.Error(w, "This is a proxy server; configure it as your HTTP proxy.", http.StatusBadRequest)
		return
	}
	if blocklist.IsBlocked(r.Host) {
		http.Error(w, "This domain has been blocked by the proxy administrator.", http.StatusForbidden)
		logRequest(r, http.StatusForbidden, "BLOCKED")
		return
	}
	if isConnect {
		p.tunnel(w, r)
		return
	}
	p.forward(w, r)
}

func (p *Proxy) forward(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	key := cacheKey(r)

	if mayLookup(r) {
		if data, ok := p.cache.Get(key); ok && writeCached(w, r, data, start) {
			return
		}
	}

	rp := httputil.ReverseProxy{
		Transport:     p.transport,
		FlushInterval: -1, // stream responses as they arrive
		Rewrite: func(pr *httputil.ProxyRequest) {
			// ReverseProxy drops query parameters it cannot parse; keep them.
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
		},
		ModifyResponse: func(resp *http.Response) error {
			elapsed := time.Since(start)
			console.GlobalTimingStats.RecordNonCachedRequest(elapsed)
			logRequest(r, resp.StatusCode, "MISS "+formatMs(elapsed))
			if ttl := cacheTTL(r, resp); ttl > 0 {
				expires := start.Add(ttl)
				header := resp.Header.Clone()
				resp.Body = &recorder{ReadCloser: resp.Body, done: func(body []byte) {
					p.cache.Set(key, encodeResponse(header, body), time.Until(expires))
				}}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			upstreamError(w, r, err)
		},
	}
	rp.ServeHTTP(w, r)
}

// tunnel connects a CONNECT client to its target and copies bytes both ways.
func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	target, err := p.dialer.DialContext(r.Context(), "tcp", r.Host)
	if err != nil {
		upstreamError(w, r, err)
		return
	}
	defer target.Close()

	client, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "Tunnelling unsupported", http.StatusInternalServerError)
		return
	}
	defer client.Close()

	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	logRequest(r, http.StatusOK, "TUNNEL")

	done := make(chan struct{})
	go func() {
		defer close(done)
		// Read through buf: it may already hold bytes sent after the headers.
		pipe(target, client, buf.Reader)
	}()
	pipe(client, target, target)
	<-done
}

// pipe copies r, which reads from src, to dst. A clean end of stream is passed
// on as a half-close so the other direction can finish; an error ends both.
func pipe(dst, src net.Conn, r io.Reader) {
	if _, err := io.Copy(dst, r); err != nil {
		dst.Close()
		src.Close()
		return
	}
	if c, ok := dst.(interface{ CloseWrite() error }); ok {
		c.CloseWrite()
	}
}

var errAdminPort = errors.New("refusing to proxy to the admin server")

// refuseAdmin stops proxy clients using the proxy to reach the unauthenticated
// admin server. It runs after DNS resolution, so a hostname cannot dodge it.
func (p *Proxy) refuseAdmin(_, address string, _ syscall.RawConn) error {
	addr, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if addr.Port() == p.adminPort && isLocal(addr.Addr().Unmap()) {
		return errAdminPort
	}
	return nil
}

func isLocal(ip netip.Addr) bool {
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip.WithZone("").AsSlice()) {
			return true
		}
	}
	return false
}

func upstreamError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, errAdminPort) {
		status = http.StatusForbidden
	}
	if !errors.Is(err, context.Canceled) { // the client hung up
		logRequest(r, status, err.Error())
	}
	http.Error(w, http.StatusText(status), status)
}

// encodeResponse serialises a complete 200 response for the cache.
func encodeResponse(header http.Header, body []byte) []byte {
	if header.Get("Date") == "" {
		header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	}
	var buf bytes.Buffer
	(&http.Response{
		StatusCode:    http.StatusOK,
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}).Write(&buf)
	return buf.Bytes()
}

func writeCached(w http.ResponseWriter, r *http.Request, data []byte, start time.Time) bool {
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(data)), r)
	if err != nil {
		return false
	}
	elapsed := time.Since(start)
	console.GlobalTimingStats.RecordCachedRequest(elapsed)
	logRequest(r, resp.StatusCode, "HIT "+formatMs(elapsed))
	for name, values := range resp.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
	return true
}

func formatMs(d time.Duration) string {
	return fmt.Sprintf("%.2fms", float64(d.Microseconds())/1000)
}

func logRequest(r *http.Request, status int, note string) {
	target := r.Host
	if r.Method != http.MethodConnect {
		target = r.URL.Redacted()
	}
	entry := fmt.Sprintf("[%s] %s %s %d %s", time.Now().Format(time.RFC3339), r.Method, target, status, note)
	fmt.Println(entry)
	console.BroadcastLog(entry)
}
