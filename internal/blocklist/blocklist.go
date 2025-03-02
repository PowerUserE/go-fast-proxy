
package blocklist

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
)

var (
	BlockedDomains sync.Map
	Debug = true // Set to false in production
)

// ExtractDomain extracts the domain from a URL string or host:port
func ExtractDomain(urlStr string) string {
	// Special handling for host:port format (CONNECT requests)
	if strings.Contains(urlStr, ":") && !strings.Contains(urlStr, "://") {
		host := strings.Split(urlStr, ":")[0]
		return strings.ToLower(host)
	}
	
	// Ensure URL has a scheme
	if !strings.Contains(urlStr, "://") {
		urlStr = "http://" + urlStr
	}
	
	parsed, err := url.Parse(urlStr)
	if err != nil {
		if Debug {
			fmt.Printf("Error parsing URL '%s': %v\n", urlStr, err)
		}
		return ""
	}
	
	// Return domain in lowercase (domains are case-insensitive)
	return strings.ToLower(parsed.Hostname())
}

// IsDomainBlocked checks if a domain or any of its parent domains are blocked
func IsDomainBlocked(domain string) bool {
	domain = strings.ToLower(domain)
	
	// Direct match
	if _, ok := BlockedDomains.Load(domain); ok {
		return true
	}
	
	// Check for parent domain or subdomain matches
	result := false
	BlockedDomains.Range(func(key, _ interface{}) bool {
		blockedDomain := key.(string)
		
		// Check if domain is a subdomain of blockedDomain
		// or if blockedDomain is a subdomain of domain
		if domain == blockedDomain || 
		   strings.HasSuffix(domain, "."+blockedDomain) || 
		   strings.HasSuffix(blockedDomain, "."+domain) {
			result = true
			return false // Stop iteration
		}
		return true
	})
	
	return result
}

// IsBlocked checks if a URL or host:port's domain is blocked
func IsBlocked(urlOrHost string) bool {
	domain := ExtractDomain(urlOrHost)
	if domain == "" {
		return false
	}
	
	blocked := IsDomainBlocked(domain)
	if Debug {
		if blocked {
			fmt.Printf("BLOCKED domain: %s (from: %s)\n", domain, urlOrHost)
		} else {
			fmt.Printf("ALLOWED domain: %s (from: %s)\n", domain, urlOrHost)
		}
	}
	
	return blocked
}

// Add extracts domain from a URL and adds it to the blocklist
func Add(urlStr string) {
	domain := ExtractDomain(urlStr)
	if domain == "" {
		return
	}
	
	BlockedDomains.Store(domain, struct{}{})
	if Debug {
		fmt.Printf("Added domain to blocklist: %s\n", domain)
	}
}

// Remove extracts domain from a URL and removes it from the blocklist
func Remove(urlStr string) {
	domain := ExtractDomain(urlStr)
	if domain == "" {
		return
	}
	
	BlockedDomains.Delete(domain)
	if Debug {
		fmt.Printf("Removed domain from blocklist: %s\n", domain)
	}
}

// GetAllBlocked returns a list of all blocked domains
func GetAllBlocked() []string {
	var domains []string
	BlockedDomains.Range(func(key, _ interface{}) bool {
		domains = append(domains, key.(string))
		return true
	})
	return domains
}