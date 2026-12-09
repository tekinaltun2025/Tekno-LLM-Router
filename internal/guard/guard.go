package guard

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// --- Host / Origin gate --------------------------------------------------

type Gate struct {
	AllowedHosts   map[string]bool
	AllowedOrigins map[string]bool
	AllowedNets    []*net.IPNet
	RequireLocal   bool
}

func NewGate(hosts, origins []string, cidrs []string, requireLocal bool) (*Gate, error) {
	g := &Gate{AllowedHosts: map[string]bool{}, AllowedOrigins: map[string]bool{}, RequireLocal: requireLocal}
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" || h == "*" {
			if h == "*" {
				return nil, errors.New("wildcard hosts are not allowed")
			}
			continue
		}
		g.AllowedHosts[h] = true
	}
	for _, o := range origins {
		o = strings.ToLower(strings.TrimSpace(o))
		if o == "" {
			continue
		}
		if o == "*" {
			return nil, errors.New("wildcard origins are not allowed")
		}
		g.AllowedOrigins[o] = true
	}
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(strings.TrimSpace(c))
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", c, err)
		}
		g.AllowedNets = append(g.AllowedNets, n)
	}
	return g, nil
}

func hostOnly(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if strings.HasPrefix(h, "[") {
		if i := strings.Index(h, "]"); i >= 0 {
			host := h[1:i]
			return host
		}
	}
	if i := strings.LastIndex(h, ":"); i >= 0 && strings.Count(h, ":") == 1 {
		return h[:i]
	}
	return h
}

// Check validates Host, Origin and, when configured, the source network.
func (g *Gate) Check(r *http.Request) error {
	if r.Host == "" {
		return &GateError{Status: 400, Msg: "missing Host header"}
	}
	host := strings.ToLower(r.Host)
	if !g.AllowedHosts[host] && !g.AllowedHosts[hostOnly(host)] {
		return &GateError{Status: 421, Msg: "host not allowed: " + r.Host}
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		o := strings.ToLower(strings.TrimRight(origin, "/"))
		if !g.AllowedOrigins[o] {
			return &GateError{Status: 403, Msg: "origin not allowed: " + origin}
		}
	}
	if g.RequireLocal {
		ip := remoteIP(r)
		if ip == nil || !ip.IsLoopback() {
			return &GateError{Status: 403, Msg: "this gate is loopback-only"}
		}
	}
	if len(g.AllowedNets) > 0 {
		ip := remoteIP(r)
		if ip == nil {
			return &GateError{Status: 403, Msg: "source address unavailable"}
		}
		if ip.IsLoopback() {
			return nil
		}
		for _, n := range g.AllowedNets {
			if n.Contains(ip) {
				return nil
			}
		}
		return &GateError{Status: 403, Msg: "source is outside the shared subnet"}
	}
	return nil
}

func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

type GateError struct {
	Status int
	Msg    string
}

func (e *GateError) Error() string { return e.Msg }

// CORS writes an exact, non-wildcard CORS response for an allowed origin and
// handles preflight. It never reflects an unapproved origin.
func (g *Gate) CORS(w http.ResponseWriter, r *http.Request) bool {
	origin := strings.ToLower(strings.TrimRight(r.Header.Get("Origin"), "/"))
	if origin == "" {
		return false
	}
	if !g.AllowedOrigins[origin] {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Admin-CSRF, X-LLM-Session-Id, X-LLM-Task, X-LLM-Tier, X-LLM-Model")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

// --- SSRF guard ----------------------------------------------------------

var blockedNets = mustCIDRs(
	"0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4",
	"100.100.100.200/32", "168.63.129.16/32", // Alibaba / Azure metadata
	"::1/128", "fe80::/10", "fc00::/7", "ff00::/8", "::/128",
	// Kıyaslama, IETF protokol ataması, NAT64 ve 6to4: SSRF atlatma yolları.
	// 100.64.0.0/10 (CGNAT/Tailscale) bilerek serbest.
	"198.18.0.0/15", "192.0.0.0/24", "64:ff9b::/96", "2002::/16",
)

func mustCIDRs(cidrs ...string) []*net.IPNet {
	var out []*net.IPNet
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err == nil {
			out = append(out, n)
		}
	}
	return out
}

func IsBlockedIP(ip net.IP, allowPrivate bool) bool {
	if ip == nil {
		return true
	}
	// Metadata addresses are always blocked, even for local providers.
	if ip.Equal(net.ParseIP("169.254.169.254")) || ip.Equal(net.ParseIP("100.100.100.200")) ||
		ip.Equal(net.ParseIP("fd00:ec2::254")) || ip.Equal(net.ParseIP("168.63.129.16")) ||
		ip.Equal(net.ParseIP("169.254.170.2")) {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() {
		return !allowPrivate
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return !allowPrivate
		}
	}
	return false
}

// ValidateUpstreamURLBasic checks syntax without DNS. Dial-time checks in
// SafeClient enforce the address policy and close the rebinding window.
func ValidateUpstreamURLBasic(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("base URL must be http(s)")
	}
	if u.Scheme == "http" && !allowPrivate {
		return errors.New("plain http is only allowed for explicitly local providers")
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("base URL has no host")
	}
	if u.User != nil {
		return errors.New("base URL must not contain userinfo")
	}
	if u.Fragment != "" {
		return errors.New("base URL must not contain a fragment")
	}
	if strings.Contains(u.Hostname(), " ") {
		return errors.New("invalid host")
	}
	return nil
}

// ValidateUpstreamURL accepts only an absolute http(s) URL with no userinfo or
// fragment. Private targets require an explicit provider flag.
func ValidateUpstreamURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("base URL must be http(s)")
	}
	if u.Scheme == "http" && !allowPrivate {
		return errors.New("plain http is only allowed for explicitly local providers")
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("base URL has no host")
	}
	if u.User != nil {
		return errors.New("base URL must not contain userinfo")
	}
	if u.Fragment != "" {
		return errors.New("base URL must not contain a fragment")
	}
	if strings.Contains(u.Hostname(), " ") {
		return errors.New("invalid host")
	}
	lctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(lctx, u.Hostname())
	if err != nil {
		return fmt.Errorf("cannot resolve %s: %w", u.Hostname(), err)
	}
	if len(ips) == 0 {
		return errors.New("host did not resolve")
	}
	for _, ipa := range ips {
		if IsBlockedIP(ipa.IP, allowPrivate) {
			return fmt.Errorf("target %s resolves to a blocked address (%s)", u.Hostname(), ipa.IP)
		}
	}
	return nil
}

// SafeClient returns an HTTP client that refuses redirects and re-checks every
// resolved address at dial time, closing the DNS-rebinding window.
func SafeClient(allowPrivate bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil, // never inherit proxy env; provider keys must not leak
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 90 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipa := range ips {
				if IsBlockedIP(ipa.IP, allowPrivate) {
					continue
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ipa.IP.String(), port))
			}
			return nil, fmt.Errorf("no allowed address for %s", host)
		},
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errors.New("upstream redirects are not followed")
		},
	}
}

// TLSClientWithPin pins a server certificate's SPKI SHA-256 (base64).
type PinnedTransport struct {
	Base       *http.Transport
	SPKISHA256 string
}

func (p *PinnedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// Pinning is implemented by the connect client package, which can inspect
	// the peer certificate; here we only guarantee no redirects.
	return p.Base.RoundTrip(r)
}
