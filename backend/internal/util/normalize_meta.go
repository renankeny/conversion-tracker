package util

import (
	"net"
	"strings"
	"unicode"
)

var cgnatNet = mustParseCIDR("100.64.0.0/10")

func mustParseCIDR(cidr string) *net.IPNet {
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return ipNet
}

var bogusPersonNameSet = map[string]struct{}{
	"null": {}, "undefined": {}, "none": {}, "nan": {}, "n/a": {}, "s/n": {},
	"visitante": {}, "visitor": {}, "cliente": {}, "client": {}, "customer": {},
	"lead": {}, "usuario": {}, "user": {}, "anonimo": {}, "anonymous": {},
	"desconhecido": {}, "unknown": {}, "whatsapp": {}, "semnome": {}, "naoinformado": {},
}

var honorificPrefixes = map[string]struct{}{
	"dr": {}, "dra": {}, "sr": {}, "sra": {}, "srta": {},
	"mr": {}, "mrs": {}, "ms": {}, "miss": {}, "prof": {},
}

var botOrServerUAPrefixes = []string{
	"axios/", "curl/", "python-requests", "python-urllib", "aiohttp/",
	"go-http-client", "node-fetch", "undici", "postmanruntime", "insomnia/",
	"okhttp/", "java/", "apache-httpclient", "guzzlehttp", "libwww-perl",
}

// NormalizeExternalID aplica lowercase e remove espaços em branco, idêntico ao fbevents.js e Meta Business SDK.
func NormalizeExternalID(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if IsSHA256Hex(trimmed) {
		return strings.ToLower(trimmed)
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	out := b.String()
	if out == "null" || out == "undefined" || out == "none" || out == "nan" {
		return ""
	}
	return out
}

// NormalizeMetaZip aplica exatamente a normalização de código postal do fbevents.js e Meta Business SDK:
// lowercase, sem espaços, primeiro segmento antes do hífen ("-"), apenas [a-z0-9] e mínimo de 2 caracteres.
func NormalizeMetaZip(s, country string) string {
	trimmed := strings.ToLower(strings.TrimSpace(s))
	if trimmed == "" {
		return ""
	}
	if IsSHA256Hex(trimmed) {
		return trimmed
	}
	if _, bad := bogusLocationSet[trimmed]; bad {
		return ""
	}
	prefix := strings.SplitN(trimmed, "-", 2)[0]
	out := make([]rune, 0, len(prefix))
	allDigits := true
	allZeros := true
	for _, r := range prefix {
		if r >= '0' && r <= '9' {
			if r != '0' {
				allZeros = false
			}
			out = append(out, r)
			continue
		}
		if r >= 'a' && r <= 'z' {
			allDigits = false
			allZeros = false
			out = append(out, r)
		}
	}
	if len(out) < 2 {
		return ""
	}
	if allDigits && allZeros {
		return ""
	}
	normCountry := NormalizeCountry(country)
	if normCountry == "us" && allDigits && len(out) > 5 {
		return string(out[:5])
	}
	return string(out)
}

// SplitAndNormalizePersonName limpa títulos, placeholders inválidos e separa nome completo em (fn, ln) quando lastName vem vazio.
func SplitAndNormalizePersonName(firstName, lastName string) (string, string) {
	fnTrim := strings.TrimSpace(firstName)
	lnTrim := strings.TrimSpace(lastName)
	fnPreHashed := IsSHA256Hex(fnTrim)
	lnPreHashed := IsSHA256Hex(lnTrim)

	if fnPreHashed && lnPreHashed {
		return strings.ToLower(fnTrim), strings.ToLower(lnTrim)
	}
	if fnPreHashed {
		return strings.ToLower(fnTrim), joinPersonTokens(cleanPersonTokens(lnTrim))
	}
	if lnPreHashed {
		return joinPersonTokens(cleanPersonTokens(fnTrim)), strings.ToLower(lnTrim)
	}

	fnTokens := cleanPersonTokens(fnTrim)
	lnTokens := cleanPersonTokens(lnTrim)
	if len(lnTokens) > 0 {
		return joinPersonTokens(fnTokens), joinPersonTokens(lnTokens)
	}
	if len(fnTokens) == 0 {
		return "", ""
	}
	if len(fnTokens) == 1 {
		return fnTokens[0], ""
	}
	return fnTokens[0], fnTokens[len(fnTokens)-1]
}

func cleanPersonTokens(raw string) []string {
	if raw == "" {
		return nil
	}
	words := strings.Fields(raw)
	tokens := make([]string, 0, len(words))
	for _, w := range words {
		normWord := NormalizeName(w)
		if normWord != "" {
			tokens = append(tokens, normWord)
		}
	}
	if len(tokens) >= 2 {
		if _, isHonorific := honorificPrefixes[tokens[0]]; isHonorific {
			tokens = tokens[1:]
		}
	}
	if len(tokens) == 0 {
		return nil
	}
	joined := strings.Join(tokens, "")
	if _, bad := bogusPersonNameSet[joined]; bad {
		return nil
	}
	if len(tokens) == 1 {
		if _, bad := bogusPersonNameSet[tokens[0]]; bad {
			return nil
		}
	}
	return tokens
}

func joinPersonTokens(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	return strings.Join(tokens, "")
}

// SanitizePublicClientIP devolve apenas IPs públicos roteáveis válidos (IPv4 ou IPv6), descartando loopback, LAN, Docker e CGNAT.
func SanitizePublicClientIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.IndexByte(s, ','); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	ip := net.ParseIP(s)
	if ip == nil {
		host, _, err := net.SplitHostPort(s)
		if err == nil {
			s = host
		}
		if idx := strings.IndexByte(s, '%'); idx >= 0 {
			s = s[:idx]
		}
		ip = net.ParseIP(s)
	}
	if ip == nil {
		return ""
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || cgnatNet.Contains(ip) {
		return ""
	}
	return ip.String()
}

// SanitizeClientUserAgent descarta user-agents vazios, placeholders ou oriundos de bibliotecas HTTP server-side.
func SanitizeClientUserAgent(raw string) string {
	ua := strings.TrimSpace(raw)
	if len(ua) < 8 {
		return ""
	}
	lower := strings.ToLower(ua)
	if lower == "null" || lower == "undefined" || lower == "none" || lower == "unknown" {
		return ""
	}
	for _, prefix := range botOrServerUAPrefixes {
		if strings.Contains(lower, prefix) {
			return ""
		}
	}
	return ua
}
