// Package http provides stdlib net/http authentication/authorization middlewares,
// trusted-proxy ClientContext extraction, and __Host- cookie helpers.
package http

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// ClientOption configures ExtractClientContext.
type ClientOption func(*clientConfig)

type clientConfig struct {
	trustedProxies []netip.Prefix
	fpHeader       string
	countryHeader  string
	asnHeader      string
}

// WithTrustedProxies restricts X-Forwarded-For / X-Real-IP / geo / fingerprint header parsing
// to requests whose direct peer RemoteAddr falls inside prefixes.
func WithTrustedProxies(prefixes ...netip.Prefix) ClientOption {
	return func(c *clientConfig) {
		c.trustedProxies = append(c.trustedProxies, prefixes...)
	}
}

// WithTrustedProxyCIDRs parses CIDR strings into TrustedProxies.
func WithTrustedProxyCIDRs(cidrs ...string) ClientOption {
	return func(c *clientConfig) {
		for _, raw := range cidrs {
			if p, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil {
				c.trustedProxies = append(c.trustedProxies, p)
			}
		}
	}
}

// WithClientHeaders overrides the proxy-injected fingerprint, country, and ASN header names.
func WithClientHeaders(fingerprintHdr, countryHdr, asnHdr string) ClientOption {
	return func(c *clientConfig) {
		if fingerprintHdr != "" {
			c.fpHeader = fingerprintHdr
		}
		if countryHdr != "" {
			c.countryHeader = countryHdr
		}
		if asnHdr != "" {
			c.asnHeader = asnHdr
		}
	}
}

// ExtractClientContext extracts ClientContext from r. By default it uses RemoteAddr only
// to prevent X-Forwarded-For spoofing unless TrustedProxies is explicitly configured.
func ExtractClientContext(r *http.Request, opts ...ClientOption) auth.ClientContext {
	if r == nil {
		return auth.ClientContext{}
	}
	cfg := clientConfig{
		fpHeader:      "X-Device-Fingerprint",
		countryHeader: "CF-IPCountry",
		asnHeader:     "X-Client-ASN",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	peerIP := parseRemoteIP(r.RemoteAddr)
	ip := peerIP

	cc := auth.ClientContext{
		UserAgent: r.UserAgent(),
	}

	if isTrustedPeer(peerIP, cfg.trustedProxies) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.SplitN(xff, ",", 2)[0])
			if first != "" {
				ip = first
			}
		} else if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			ip = xri
		}
		cc.Fingerprint = r.Header.Get(cfg.fpHeader)
		cc.Country = r.Header.Get(cfg.countryHeader)
		cc.ASN = r.Header.Get(cfg.asnHeader)
	}

	cc.IP = ip
	cc.Subnet = auth.NormalizeSubnet(ip)
	return cc
}

func parseRemoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

func isTrustedPeer(ipStr string, prefixes []netip.Prefix) bool {
	if len(prefixes) == 0 || ipStr == "" {
		return false
	}
	addr, err := netip.ParseAddr(ipStr)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
