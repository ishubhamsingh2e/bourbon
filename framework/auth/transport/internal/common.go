package internal

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// ExtractClient extracts ClientContext from peerIP and a header lookup function.
func ExtractClient(peerIP string, trustedProxies []netip.Prefix, fpHeader, countryHeader, asnHeader string, headerFn func(string) string) auth.ClientContext {
	ip := peerIP
	cc := auth.ClientContext{
		UserAgent: headerFn("User-Agent"),
	}
	if IsTrustedPeer(peerIP, trustedProxies) {
		if xff := headerFn("X-Forwarded-For"); xff != "" {
			if first := strings.TrimSpace(strings.SplitN(xff, ",", 2)[0]); first != "" {
				ip = first
			}
		} else if xri := strings.TrimSpace(headerFn("X-Real-IP")); xri != "" {
			ip = xri
		}
		cc.Fingerprint = headerFn(fpHeader)
		cc.Country = headerFn(countryHeader)
		cc.ASN = headerFn(asnHeader)
	}
	cc.IP = ip
	cc.Subnet = auth.NormalizeSubnet(ip)
	return cc
}

// ParseRemoteIP strips the port from remoteAddr if present.
func ParseRemoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

// IsTrustedPeer reports whether ipStr falls within any trusted CIDR prefix.
func IsTrustedPeer(ipStr string, prefixes []netip.Prefix) bool {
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

// NormalizeCookie normalizes cookie name, __Host- path enforcement, and SameSite defaults.
func NormalizeCookie(name, path string, sameSite http.SameSite) (string, string, http.SameSite) {
	if name == "" {
		name = "__Host-bourbon_session"
	}
	if path == "" || strings.HasPrefix(name, "__Host-") {
		path = "/"
	}
	if sameSite == 0 {
		sameSite = http.SameSiteLaxMode
	}
	return name, path, sameSite
}
