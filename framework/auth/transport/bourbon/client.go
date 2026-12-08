// Package bourbon provides Bourbon *core.Context authentication/authorization middlewares,
// trusted-proxy ClientContext extraction, and __Host- cookie helpers isolated inside framework/auth.
package bourbon

import (
	"net/netip"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/transport/internal"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// ClientOption configures ExtractClientContext.
type ClientOption func(*clientConfig)

type clientConfig struct {
	trustedProxies []netip.Prefix
	fpHeader       string
	countryHeader  string
	asnHeader      string
}

// WithTrustedProxies restricts forwarded header parsing to requests whose direct peer RemoteAddr
// falls within prefixes.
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

// ExtractClientContext extracts ClientContext from c. By default it uses RemoteAddr only
// to prevent X-Forwarded-For spoofing unless TrustedProxies is explicitly configured.
func ExtractClientContext(c *core.Context, opts ...ClientOption) auth.ClientContext {
	if c == nil || c.Transport() == nil {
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

	peerIP := remoteIP(c.Transport())
	return internal.ExtractClient(peerIP, cfg.trustedProxies, cfg.fpHeader, cfg.countryHeader, cfg.asnHeader, c.Header)
}

func remoteIP(t core.Transport) string {
	if ip := t.RemoteIP(); ip != nil {
		return ip.String()
	}
	return internal.ParseRemoteIP(t.RemoteAddr())
}
