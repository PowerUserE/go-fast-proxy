package handler

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The cache is shared between everyone using the proxy, so the rules here are
// stricter than RFC 9111 requires: when in doubt, a response is not cached.

// maxCachedBody bounds the memory one cached response can use.
const maxCachedBody = 1 << 20

// cacheKey includes Accept-Encoding because that is the one Vary we allow.
func cacheKey(r *http.Request) string {
	return r.URL.String() + "\n" + strings.Join(r.Header.Values("Accept-Encoding"), ",")
}

// isShareable reports whether a request carries nothing that could make its
// response specific to one user or to part of the resource.
func isShareable(r *http.Request) bool {
	return r.Method == http.MethodGet && r.ContentLength == 0 && r.URL.User == nil &&
		!hasAny(r.Header, "Authorization", "Cookie", "Range")
}

// mayLookup is false when the client asks for a fresh copy, such as a reload.
func mayLookup(r *http.Request) bool {
	return isShareable(r) && !hasAny(r.Header, "Cache-Control", "Pragma")
}

// cacheTTL returns how long a response may be cached, or 0 for not at all. The
// origin has to opt in with max-age or s-maxage.
func cacheTTL(r *http.Request, resp *http.Response) time.Duration {
	if _, noStore := cacheControl(r.Header)["no-store"]; noStore || !isShareable(r) {
		return 0
	}
	if resp.StatusCode != http.StatusOK || hasAny(resp.Header, "Set-Cookie") || len(resp.Trailer) > 0 {
		return 0
	}
	for _, v := range resp.Header.Values("Vary") {
		if !strings.EqualFold(strings.TrimSpace(v), "Accept-Encoding") {
			return 0
		}
	}
	// Without a length or chunking, a truncated body looks like a complete one.
	if resp.ContentLength > maxCachedBody || (resp.ContentLength < 0 && len(resp.TransferEncoding) == 0) {
		return 0
	}

	cc := cacheControl(resp.Header)
	for _, directive := range []string{"no-store", "no-cache", "private"} {
		if _, ok := cc[directive]; ok {
			return 0
		}
	}
	maxAge, ok := cc["s-maxage"]
	if !ok {
		maxAge = cc["max-age"]
	}
	// 31 bits keeps the duration from overflowing. Invalid values give 0.
	ttl, err := strconv.ParseUint(maxAge, 10, 31)
	if err != nil {
		return 0
	}
	// Time already spent in caches between the origin and us.
	age, err := strconv.ParseUint(resp.Header.Get("Age"), 10, 31)
	if err != nil && hasAny(resp.Header, "Age") {
		return 0
	}
	return time.Duration(int64(ttl)-int64(age)) * time.Second
}

// cacheControl parses Cache-Control into lower-case directives and values.
func cacheControl(h http.Header) map[string]string {
	directives := map[string]string{}
	for _, d := range strings.Split(strings.Join(h.Values("Cache-Control"), ","), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(d), "=")
		directives[strings.ToLower(strings.TrimSpace(name))] = strings.TrimSpace(value)
	}
	return directives
}

func hasAny(h http.Header, names ...string) bool {
	for _, name := range names {
		if len(h.Values(name)) > 0 {
			return true
		}
	}
	return false
}

// recorder copies a body as it streams past and calls done once it has been
// read to a clean end. Truncated and oversized bodies never reach done.
type recorder struct {
	io.ReadCloser
	buf  bytes.Buffer
	done func([]byte)
}

func (r *recorder) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if r.done == nil {
		return n, err
	}
	if r.buf.Len()+n > maxCachedBody {
		r.done, r.buf = nil, bytes.Buffer{}
		return n, err
	}
	r.buf.Write(p[:n])
	if err == io.EOF {
		r.done(r.buf.Bytes())
		r.done = nil
	}
	return n, err
}
