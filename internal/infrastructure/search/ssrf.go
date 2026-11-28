package search

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxFetchRedirects = 3

// resolverLookupIPAddr はテストで差し替え可能（DNS リバインディング検査用）。
var resolverLookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// checkIP は lookup / リダイレクト先として許可するか判定する。
func checkIP(ip net.IP, permitLoopback bool) error {
	if len(ip) == 0 || ip.IsUnspecified() {
		return fmt.Errorf("blocked: unspecified address")
	}
	if ip.IsMulticast() {
		return fmt.Errorf("blocked: multicast address")
	}
	if ip.IsLoopback() {
		if permitLoopback {
			return nil
		}
		return fmt.Errorf("blocked: loopback address")
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return fmt.Errorf("blocked: link-local address")
	}
	if ip.IsPrivate() {
		return fmt.Errorf("blocked: private address")
	}
	if ip4 := ip.To4(); ip4 != nil {
		// CGNAT 100.64.0.0/10
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return fmt.Errorf("blocked: cgnat address")
		}
		return nil
	}
	// IPv6 ULA fc00::/7
	if len(ip) == net.IPv6len && (ip[0]&0xfe == 0xfc) {
		return fmt.Errorf("blocked: ula address")
	}
	return nil
}

func validateHost(ctx context.Context, host string, permitLoopback bool) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("blocked: empty host")
	}
	if strings.EqualFold(host, "localhost") {
		if permitLoopback {
			return nil
		}
		return fmt.Errorf("blocked: localhost")
	}
	if ip := net.ParseIP(host); ip != nil {
		return checkIP(ip, permitLoopback)
	}
	ips, err := resolverLookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve host: %w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("blocked: no addresses for host")
	}
	for _, ia := range ips {
		if err := checkIP(ia.IP, permitLoopback); err != nil {
			return err
		}
	}
	return nil
}

func validateFetchURL(ctx context.Context, raw string, permitLoopback bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("blocked: scheme %q", scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("blocked: missing host")
	}
	if err := validateHost(ctx, u.Hostname(), permitLoopback); err != nil {
		return nil, err
	}
	return u, nil
}

func newSafeHTTPClient(timeout time.Duration, permitLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if err := validateHost(ctx, host, permitLoopback); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxFetchRedirects {
				return fmt.Errorf("too many redirects")
			}
			if _, err := validateFetchURL(req.Context(), req.URL.String(), permitLoopback); err != nil {
				return err
			}
			return nil
		},
	}
}

func isAllowedContentType(ct string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	switch base {
	case "text/html", "text/plain", "application/xhtml+xml":
		return true
	default:
		return false
	}
}