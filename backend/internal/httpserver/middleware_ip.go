package httpserver

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/cors"

	"github.com/renankeny/conversion-tracker/backend/internal/config"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

var localProxyCIDRs = mustParseCIDRs([]string{
	"127.0.0.0/8",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"::1/128",
	"fc00::/7",
	"fe80::/10",
})

var cloudflareProxyCIDRs = mustParseCIDRs([]string{
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
})

func mustParseCIDRs(raw []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(raw))
	for _, s := range raw {
		_, cidr, err := net.ParseCIDR(s)
		if err == nil {
			out = append(out, cidr)
		}
	}
	return out
}

func ipInCIDRs(ip net.IP, cidrs []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	for _, cidr := range cidrs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

func isTrustedProxyIP(ip net.IP) bool {
	return ipInCIDRs(ip, localProxyCIDRs) || ipInCIDRs(ip, cloudflareProxyCIDRs)
}

// TrustedRealIP extrai X-Forwarded-For / X-Real-IP somente quando a conexão
// TCP imediata vem de um proxy reverso confiável (loopback / rede privada Docker / Cloudflare).
// Requisições externas diretas não conseguem forjar o IP real.
func TrustedRealIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteHost := r.RemoteAddr
		if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			remoteHost = h
		}
		remoteIP := net.ParseIP(strings.TrimSpace(remoteHost))
		if isTrustedProxyIP(remoteIP) {
			if realIP := extractForwardedClientIP(r, remoteIP); realIP != "" {
				r.RemoteAddr = realIP
			}
		}
		next.ServeHTTP(w, r)
	})
}

func extractForwardedClientIP(r *http.Request, remoteIP net.IP) string {
	cfHeader := strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))
	cfIP := net.ParseIP(cfHeader)
	if cfIP != nil && canTrustCFHeader(r, remoteIP, cfIP) {
		return cfIP.String()
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		// Percorre da direita para a esquerda e escolhe o primeiro IP público válido
		// adicionado pelo proxy confiável mais externo.
		var firstValid string
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			ip := net.ParseIP(cand)
			if ip == nil {
				continue
			}
			if firstValid == "" {
				firstValid = ip.String()
			}
			if !isTrustedProxyIP(ip) {
				return ip.String()
			}
		}
		if firstValid != "" {
			return firstValid
		}
	}
	if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
		if ip := net.ParseIP(xrip); ip != nil {
			return ip.String()
		}
	}
	return ""
}

func canTrustCFHeader(r *http.Request, remoteIP, cfIP net.IP) bool {
	if ipInCIDRs(remoteIP, cloudflareProxyCIDRs) {
		return true
	}
	xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if xff == "" {
		return true
	}
	parts := strings.Split(xff, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(parts[i]))
		if ip == nil || ipInCIDRs(ip, localProxyCIDRs) {
			continue
		}
		return ipInCIDRs(ip, cloudflareProxyCIDRs) || ip.Equal(cfIP)
	}
	return true
}

func buildCORS(cfg *config.Config, set *util.DomainSet) func(http.Handler) http.Handler {
	adminOrigin := normalizeOrigin(cfg.AppURL)
	allowedHeaders := []string{"Authorization", "X-API-Key", "Content-Type", "Accept", "X-Account-ID", "Mcp-Session-Id"}
	exposedHeaders := []string{"Mcp-Session-Id"}
	if !cfg.StrictCORS {
		return cors.Handler(cors.Options{
			AllowOriginFunc:  func(_ *http.Request, _ string) bool { return true },
			AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders:   allowedHeaders,
			ExposedHeaders:   exposedHeaders,
			AllowCredentials: true,
			MaxAge:           300,
		})
	}
	return cors.Handler(cors.Options{
		AllowOriginFunc: func(_ *http.Request, origin string) bool {
			if adminOrigin != "" && strings.EqualFold(origin, adminOrigin) {
				return true
			}
			return set != nil && set.AllowOrigin(origin)
		},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   allowedHeaders,
		ExposedHeaders:   exposedHeaders,
		AllowCredentials: true,
		MaxAge:           300,
	})
}

func normalizeOrigin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

