// Package blocklist holds the set of blocked domains. It lives in memory only.
package blocklist

import (
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
)

// BlockedDomains maps normalised domains (see ExtractDomain) to struct{}{}.
var BlockedDomains sync.Map

// ExtractDomain returns the normalised host of a URL, host, host:port or IP
// address, or "" if there is none.
func ExtractDomain(s string) string {
	s = strings.TrimSpace(s)

	// A bare IPv6 address would otherwise look like host:port.
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return normaliseIP(ip)
	}

	if i := strings.Index(s, "://"); i < 0 || strings.ContainsAny(s[:i], "/?#") {
		s = "http://" + s
	}
	parsed, err := url.Parse(s)
	if err != nil {
		return ""
	}

	// "example.com." is the same host as "example.com".
	host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return normaliseIP(ip)
	}
	return host
}

func normaliseIP(ip netip.Addr) string {
	return ip.Unmap().WithZone("").String()
}

// IsBlocked reports whether the host of a URL or host:port, or any parent
// domain of it, is blocked.
func IsBlocked(urlOrHost string) bool {
	domain := ExtractDomain(urlOrHost)
	for domain != "" {
		if _, ok := BlockedDomains.Load(domain); ok {
			return true
		}
		_, domain, _ = strings.Cut(domain, ".")
	}
	return false
}

// Add blocks the domain of a URL, along with its subdomains.
func Add(urlStr string) {
	if domain := ExtractDomain(urlStr); domain != "" {
		BlockedDomains.Store(domain, struct{}{})
	}
}

// Remove unblocks the domain of a URL.
func Remove(urlStr string) {
	BlockedDomains.Delete(ExtractDomain(urlStr))
}

// GetAllBlocked returns the blocked domains in alphabetical order. It is never
// nil, so it encodes as a JSON array even when empty.
func GetAllBlocked() []string {
	domains := []string{}
	BlockedDomains.Range(func(key, _ any) bool {
		domains = append(domains, key.(string))
		return true
	})
	sort.Strings(domains)
	return domains
}
