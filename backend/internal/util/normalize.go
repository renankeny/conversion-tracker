package util

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var metaEmailRe = regexp.MustCompile("^[a-z0-9!#$%&'*+/=?^_`{|}~-]+(?:\\.[a-z0-9!#$%&'*+/=?^_`{|}~-]+)*@(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\\.)+[a-z0-9]{2,}$")

var bogusEmailSet = map[string]struct{}{
	"sem@email.com":                 {},
	"sememail@sememail.com":         {},
	"nao@informado.com":             {},
	"naoinformado@naoinformado.com": {},
	"ni@ni.com":                     {},
}

var bogusLocationSet = map[string]struct{}{
	"null": {}, "undefined": {}, "none": {}, "nan": {}, "n/a": {}, "s/n": {},
	"unknown": {}, "desconhecido": {}, "nao informado": {}, "naoinformado": {},
	"sem estado": {}, "sem cidade": {}, "xx": {}, "zz": {}, "--": {},
}

// IsSHA256Hex verifica se s já é um digest SHA-256 hexadecimal válido de 64 caracteres,
// prevenindo double-hashing quando payloads de API/webhook já chegam hasheados.
func IsSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < 64; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// NormalizeName remove acentos latinos, marcas NFD, espaços, números e pontuação, mantendo letras Unicode lowercase.
func NormalizeName(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if IsSHA256Hex(trimmed) {
		return strings.ToLower(trimmed)
	}
	folded := stripAccents(strings.ToLower(trimmed))
	out := make([]rune, 0, len(folded))
	for _, r := range folded {
		if unicode.IsLetter(r) {
			out = append(out, r)
		}
	}
	return string(out)
}

// NormalizeCity aplica a regra estrita do fbevents.js/CAPI para ct: lowercase, sem acentos, apenas letras ASCII [a-z].
func NormalizeCity(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if IsSHA256Hex(trimmed) {
		return strings.ToLower(trimmed)
	}
	folded := stripAccents(strings.ToLower(trimmed))
	collapsed := strings.Join(strings.Fields(folded), " ")
	if _, bad := bogusLocationSet[collapsed]; bad {
		return ""
	}
	out := make([]rune, 0, len(folded))
	for _, r := range folded {
		if r >= 'a' && r <= 'z' {
			out = append(out, r)
		}
	}
	if len(out) < 2 {
		return ""
	}
	return string(out)
}

// NormalizeEmail aplica lowercase, trim, remoção de ponto final acidental e validação estrutural compatível com Meta CAPI.
func NormalizeEmail(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if IsSHA256Hex(trimmed) {
		return strings.ToLower(trimmed)
	}
	clean := strings.ToLower(strings.TrimRight(trimmed, "."))
	clean = strings.ReplaceAll(clean, " ", "")
	if _, bad := bogusEmailSet[clean]; bad {
		return ""
	}
	if !metaEmailRe.MatchString(clean) {
		return ""
	}
	atIdx := strings.IndexByte(clean, '@')
	local := clean[:atIdx]
	if local == "null" || local == "undefined" || local == "none" || local == "nan" {
		return ""
	}
	return clean
}

// SHA256Hex devolve o hash SHA256 hex (lowercase) de s. Se s vazio, devolve "".
// Se s já for um hash SHA-256 hex de 64 caracteres, preserva em lowercase sem re-hashear.
func SHA256Hex(s string) string {
	if s == "" {
		return ""
	}
	if IsSHA256Hex(s) {
		return strings.ToLower(s)
	}
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func foldSpecialLatinRune(r rune) (string, bool) {
	switch r {
	case 'ł':
		return "l", true
	case 'ø':
		return "o", true
	case 'ß':
		return "ss", true
	case 'æ':
		return "ae", true
	case 'œ':
		return "oe", true
	case 'ð', 'đ':
		return "d", true
	case 'þ':
		return "th", true
	}
	return "", false
}

func stripAccents(s string) string {
	hasNonASCII := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			hasNonASCII = true
			break
		}
	}
	if !hasNonASCII {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x80 {
			b.WriteRune(r)
			continue
		}
		if r >= 0x0300 && r <= 0x036F {
			continue
		}
		if repl, ok := foldSpecialLatinRune(r); ok {
			b.WriteString(repl)
			continue
		}
		if (r >= 0x00C0 && r <= 0x024F) || (r >= 0x1E00 && r <= 0x1EFF) {
			decomposed := norm.NFD.String(string(r))
			for _, dr := range decomposed {
				if dr >= 0x0300 && dr <= 0x036F {
					continue
				}
				b.WriteRune(dr)
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// NormalizeZip remove espaços e traços mantendo alfanumérico lowercase (usado por Google Ads / TikTok / geral).
func NormalizeZip(s string) string {
	return NormalizeZipWithCountry(s, "")
}

// NormalizeZipWithCountry remove espaços e traços mantendo alfanumérico lowercase; para EUA limita a 5 dígitos.
func NormalizeZipWithCountry(s, country string) string {
	trimmed := strings.ToLower(strings.TrimSpace(s))
	if trimmed == "" {
		return ""
	}
	if IsSHA256Hex(trimmed) {
		return trimmed
	}
	isUSZipPlus4 := len(trimmed) == 10 && trimmed[5] == '-'
	out := make([]rune, 0, len(trimmed))
	allDigits := true
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			out = append(out, r)
			continue
		}
		if r >= 'a' && r <= 'z' {
			allDigits = false
			out = append(out, r)
		}
	}
	if len(out) < 2 {
		return ""
	}
	normCountry := NormalizeCountry(country)
	if (normCountry == "us" || (normCountry == "" && isUSZipPlus4)) && allDigits && len(out) >= 5 {
		return string(out[:5])
	}
	return string(out)
}
