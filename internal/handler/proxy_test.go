package handler

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PowerUserE/go-fast-proxy/internal/blocklist"
	"github.com/PowerUserE/go-fast-proxy/internal/cache"
)

// startProxy runs a proxy on loopback and returns its address and a client
// that sends everything through it.
func startProxy(t *testing.T, adminPort uint16) (string, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(New(cache.NewLRUCache(100), adminPort))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	transport := &http.Transport{Proxy: http.ProxyURL(u), DisableCompression: true}
	t.Cleanup(transport.CloseIdleConnections)
	return u.Host, &http.Client{Transport: transport, Timeout: 5 * time.Second}
}

// startOrigin serves h and counts the requests that reach it.
func startOrigin(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, hits
}

func get(t *testing.T, c *http.Client, url string, header ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

func TestForwardAndCacheHit(t *testing.T) {
	_, client := startProxy(t, 0)
	origin, hits := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		w.Header().Set("X-Origin", "yes")
		fmt.Fprint(w, r.URL.RequestURI())
	})

	for i := 0; i < 2; i++ {
		resp, body := get(t, client, origin.URL+"/page?a=1;b=2")
		if resp.StatusCode != 200 || body != "/page?a=1;b=2" || resp.Header.Get("X-Origin") != "yes" {
			t.Fatalf("request %d: %d %q %v", i, resp.StatusCode, body, resp.Header)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("origin saw %d requests, want 1", hits.Load())
	}

	get(t, client, origin.URL+"/page?a=1;b=2", "Cache-Control", "no-cache")
	if hits.Load() != 2 {
		t.Error("a reload was answered from the cache")
	}
}

func TestPostIsForwarded(t *testing.T) {
	_, client := startProxy(t, 0)
	origin, _ := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		io.Copy(w, r.Body)
	})
	resp, err := client.Post(origin.URL, "text/plain", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != 201 || string(body) != "hello" {
		t.Errorf("got %d %q", resp.StatusCode, body)
	}
}

func TestUserResponsesAreNotShared(t *testing.T) {
	_, client := startProxy(t, 0)
	origin, _ := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		fmt.Fprint(w, "account of "+r.Header.Get("Cookie"))
	})
	for _, user := range []string{"alice", "bob", ""} {
		if _, body := get(t, client, origin.URL+"/me", "Cookie", user); body != "account of "+user {
			t.Errorf("%q got %q", user, body)
		}
	}
}

func TestCacheTTL(t *testing.T) {
	const fresh = "max-age=60"
	for _, tc := range []struct {
		name      string
		method    string
		reqHeader http.Header
		status    int
		header    http.Header
		want      time.Duration
	}{
		{name: "max-age", header: http.Header{"Cache-Control": {"public, max-age=60"}}, want: time.Minute},
		{name: "s-maxage wins", header: http.Header{"Cache-Control": {"max-age=5, S-MaxAge=60"}}, want: time.Minute},
		{name: "age is deducted", header: http.Header{"Cache-Control": {fresh}, "Age": {"20"}}, want: 40 * time.Second},
		{name: "vary accept-encoding", header: http.Header{"Cache-Control": {fresh}, "Vary": {"accept-encoding"}}, want: time.Minute},
		{name: "no explicit lifetime", header: http.Header{}},
		{name: "invalid max-age", header: http.Header{"Cache-Control": {"max-age=soon"}}},
		{name: "negative max-age", header: http.Header{"Cache-Control": {"max-age=-1"}}},
		{name: "overflowing max-age", header: http.Header{"Cache-Control": {"max-age=99999999999999999999"}}},
		{name: "private", header: http.Header{"Cache-Control": {"Private, max-age=60"}}},
		{name: "private field list", header: http.Header{"Cache-Control": {`private="x", max-age=60`}}},
		{name: "no-store on second line", header: http.Header{"Cache-Control": {fresh, "no-store"}}},
		{name: "no-cache", header: http.Header{"Cache-Control": {"no-cache, max-age=60"}}},
		{name: "set-cookie", header: http.Header{"Cache-Control": {fresh}, "Set-Cookie": {"a=b"}}},
		{name: "vary cookie", header: http.Header{"Cache-Control": {fresh}, "Vary": {"Accept-Encoding, Cookie"}}},
		{name: "vary star", header: http.Header{"Cache-Control": {fresh}, "Vary": {"*"}}},
		{name: "404", status: 404, header: http.Header{"Cache-Control": {fresh}}},
		{name: "POST", method: "POST", header: http.Header{"Cache-Control": {fresh}}},
		{name: "cookie", reqHeader: http.Header{"Cookie": {"a=b"}}, header: http.Header{"Cache-Control": {fresh}}},
		{name: "authorization", reqHeader: http.Header{"Authorization": {"x"}}, header: http.Header{"Cache-Control": {fresh}}},
		{name: "range", reqHeader: http.Header{"Range": {"bytes=0-1"}}, header: http.Header{"Cache-Control": {fresh}}},
		{name: "request no-store", reqHeader: http.Header{"Cache-Control": {"no-store"}}, header: http.Header{"Cache-Control": {fresh}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.method == "" {
				tc.method = "GET"
			}
			if tc.status == 0 {
				tc.status = 200
			}
			req := httptest.NewRequest(tc.method, "http://example.com/", nil)
			if tc.reqHeader != nil {
				req.Header = tc.reqHeader
			}
			if got := cacheTTL(req, &http.Response{StatusCode: tc.status, Header: tc.header}); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLargeResponseIsNotCached(t *testing.T) {
	_, client := startProxy(t, 0)
	big := bytes.Repeat([]byte("x"), maxCachedBody+1)
	origin, hits := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		w.(http.Flusher).Flush() // chunked, so the size is not known up front
		w.Write(big)
	})
	for i := 0; i < 2; i++ {
		if _, body := get(t, client, origin.URL); len(body) != len(big) {
			t.Fatalf("got %d bytes, want %d", len(body), len(big))
		}
	}
	if hits.Load() != 2 {
		t.Errorf("origin saw %d requests, want 2", hits.Load())
	}
}

func TestTruncatedResponseIsNotCached(t *testing.T) {
	_, client := startProxy(t, 0)
	origin, hits := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "short")
	})
	for i := 0; i < 2; i++ {
		resp, err := client.Get(origin.URL)
		if err == nil {
			_, err = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
		if err == nil {
			t.Error("client was not told the response is truncated")
		}
	}
	if hits.Load() < 2 {
		t.Error("truncated response was served from the cache")
	}
}

func TestResponseIsStreamed(t *testing.T) {
	_, client := startProxy(t, 0)
	release := make(chan struct{})
	origin, _ := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "first")
		w.(http.Flusher).Flush()
		<-release
	})
	defer close(release)

	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// Would time out if the proxy waited for the whole body.
	if _, err := io.ReadFull(resp.Body, make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
}

func TestHopByHopHeadersAreDropped(t *testing.T) {
	proxy, _ := startProxy(t, 0)
	got := make(chan http.Header, 1)
	origin, _ := startOrigin(t, func(w http.ResponseWriter, r *http.Request) { got <- r.Header })

	c := dial(t, proxy)
	fmt.Fprintf(c, "GET %s/ HTTP/1.1\r\nHost: x\r\nProxy-Authorization: Basic c2VjcmV0\r\n"+
		"Proxy-Connection: keep-alive\r\nConnection: X-Hop\r\nX-Hop: 1\r\nX-End: 1\r\n\r\n", origin.URL)
	if _, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil {
		t.Fatal(err)
	}
	h := <-got
	if hasAny(h, "Proxy-Authorization", "Proxy-Connection", "Connection", "X-Hop") || !hasAny(h, "X-End") {
		t.Errorf("origin received %v", h)
	}
}

func TestConnectionIsReused(t *testing.T) {
	proxy, _ := startProxy(t, 0)
	origin, _ := startOrigin(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.URL.Path) })

	c := dial(t, proxy)
	r := bufio.NewReader(c)
	for _, path := range []string{"/one", "/two"} {
		fmt.Fprintf(c, "GET %s%s HTTP/1.1\r\nHost: x\r\n\r\n", origin.URL, path)
		resp, err := http.ReadResponse(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		if body, _ := io.ReadAll(resp.Body); string(body) != path {
			t.Errorf("got %q, want %q", body, path)
		}
	}
}

// Keeping too few idle connections makes a busy proxy run out of local ports.
func TestUpstreamConnectionsAreReused(t *testing.T) {
	_, client := startProxy(t, 0)
	const parallel, rounds = 20, 5
	var opened atomic.Int32
	var arrived sync.WaitGroup
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived.Done()
		arrived.Wait() // hold every request in the round open at once
	}))
	origin.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			opened.Add(1)
		}
	}
	origin.Start()
	defer origin.Close()

	for i := 0; i < rounds; i++ {
		arrived.Add(parallel)
		var done sync.WaitGroup
		for j := 0; j < parallel; j++ {
			done.Add(1)
			go func() {
				defer done.Done()
				resp, err := client.Get(origin.URL)
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
			}()
		}
		done.Wait()
	}
	if n := opened.Load(); n > parallel*rounds/2 {
		t.Errorf("opened %d connections for %d requests, %d at a time", n, parallel*rounds, parallel)
	}
}

func TestUpstreamFailureIs502(t *testing.T) {
	proxy, client := startProxy(t, 0)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := l.Addr().String()
	l.Close()

	if resp, _ := get(t, client, "http://"+dead); resp.StatusCode != 502 {
		t.Errorf("GET: got %d, want 502", resp.StatusCode)
	}
	if status, _, _ := connect(t, proxy, dead, ""); status != 502 {
		t.Errorf("CONNECT: got %d, want 502", status)
	}
}

func TestDirectRequestIsRejected(t *testing.T) {
	proxy, _ := startProxy(t, 0)
	// Forwarding this by its Host header would make the proxy call itself.
	if resp, _ := get(t, http.DefaultClient, "http://"+proxy+"/"); resp.StatusCode != 400 {
		t.Errorf("got %d, want 400", resp.StatusCode)
	}
}

func TestBlockedDomain(t *testing.T) {
	proxy, client := startProxy(t, 0)
	origin, hits := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
	})
	get(t, client, origin.URL) // a cached copy must not outlive a block
	blocklist.Add("127.0.0.1")
	defer blocklist.Remove("127.0.0.1")

	if resp, _ := get(t, client, origin.URL); resp.StatusCode != 403 {
		t.Errorf("GET: got %d, want 403", resp.StatusCode)
	}
	host := strings.TrimPrefix(origin.URL, "http://")
	if status, _, _ := connect(t, proxy, host, ""); status != 403 {
		t.Errorf("CONNECT: got %d, want 403", status)
	}
	// The request target decides, not a misleading Host header.
	c := dial(t, proxy)
	fmt.Fprintf(c, "GET %s/ HTTP/1.1\r\nHost: allowed.test\r\n\r\n", origin.URL)
	if resp, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || resp.StatusCode != 403 {
		t.Errorf("spoofed Host: got %v, %v", resp, err)
	}
	if hits.Load() != 1 {
		t.Errorf("origin saw %d requests, want 1", hits.Load())
	}
}

func TestAdminPortIsUnreachable(t *testing.T) {
	admin, hits := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {})
	port := uint16(admin.Listener.Addr().(*net.TCPAddr).Port)
	proxy, client := startProxy(t, port)

	for _, host := range []string{"127.0.0.1", "localhost", "0.0.0.0", "[::ffff:127.0.0.1]"} {
		target := fmt.Sprintf("%s:%d", host, port)
		if resp, _ := get(t, client, "http://"+target+"/"); resp.StatusCode != 403 {
			t.Errorf("GET %s: got %d, want 403", target, resp.StatusCode)
		}
		if status, _, _ := connect(t, proxy, target, ""); status != 403 {
			t.Errorf("CONNECT %s: got %d, want 403", target, status)
		}
	}
	if hits.Load() != 0 {
		t.Error("a request reached the admin server through the proxy")
	}
}

// connect opens a tunnel, sending early in the same write as the headers.
func connect(t *testing.T, proxy, target, early string) (int, net.Conn, *bufio.Reader) {
	t.Helper()
	c := dial(t, proxy)
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n%s", target, target, early)
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, &http.Request{Method: "CONNECT"})
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, c, r
}

func TestHTTPSTunnel(t *testing.T) {
	_, client := startProxy(t, 0)
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "secret")
	}))
	defer origin.Close()
	// Trust the test certificate: the proxy must not be the one ending TLS.
	client.Transport.(*http.Transport).TLSClientConfig = origin.Client().Transport.(*http.Transport).TLSClientConfig
	if _, body := get(t, client, origin.URL); body != "secret" {
		t.Errorf("got %q", body)
	}
}

func TestTunnelEarlyDataAndHalfClose(t *testing.T) {
	proxy, _ := startProxy(t, 0)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		got, _ := io.ReadAll(c) // returns once the client half-closes
		fmt.Fprintf(c, "echo %s", got)
	}()

	status, c, r := connect(t, proxy, l.Addr().String(), "EARLY")
	if status != 200 {
		t.Fatalf("got %d, want 200", status)
	}
	io.WriteString(c, " LATE")
	c.(*net.TCPConn).CloseWrite()
	if got, err := io.ReadAll(r); err != nil || string(got) != "echo EARLY LATE" {
		t.Errorf("got %q, %v", got, err)
	}
}
