package util

import "strings"

var countryMap = map[string]string{
	"brasil": "br", "brazil": "br", "bra": "br",
	"estados unidos": "us", "united states": "us", "united states of america": "us", "usa": "us", "eua": "us",
	"portugal": "pt", "prt": "pt",
	"espanha": "es", "spain": "es", "esp": "es",
	"alemanha": "de", "germany": "de", "deutschland": "de", "deu": "de",
	"reino unido": "gb", "united kingdom": "gb", "uk": "gb", "inglaterra": "gb", "england": "gb", "gbr": "gb",
	"franca": "fr", "france": "fr", "fra": "fr",
	"italia": "it", "italy": "it", "ita": "it",
	"argentina": "ar", "arg": "ar",
	"paraguai": "py", "paraguay": "py", "pry": "py",
	"uruguai": "uy", "uruguay": "uy", "ury": "uy",
	"chile": "cl", "chl": "cl",
	"colombia": "co", "col": "co",
	"mexico": "mx", "mex": "mx",
	"canada": "ca", "can": "ca",
	"japao": "jp", "japan": "jp", "jpn": "jp",
	"australia": "au", "aus": "au",
	"angola": "ao", "ago": "ao",
	"mocambique": "mz", "mozambique": "mz", "moz": "mz",
	"suica": "ch", "switzerland": "ch", "che": "ch",
	"irlanda": "ie", "ireland": "ie", "irl": "ie",
	"paises baixos": "nl", "holanda": "nl", "netherlands": "nl", "nld": "nl",
	"belgica": "be", "belgium": "be", "bel": "be",
	"peru": "pe", "per": "pe",
	"bolivia": "bo", "bol": "bo",
	"equador": "ec", "ecuador": "ec", "ecu": "ec",
	"venezuela": "ve", "ven": "ve",
}

// NormalizeCountry aplica o formato ISO 3166-1 alpha-2 lowercase exigido pela Meta CAPI.
func NormalizeCountry(s string) string {
	raw := strings.ToLower(strings.TrimSpace(s))
	if raw == "" {
		return ""
	}
	if IsSHA256Hex(raw) {
		return raw
	}
	folded := strings.Join(strings.Fields(stripAccents(raw)), " ")
	if _, bad := bogusLocationSet[folded]; bad {
		return ""
	}
	if len(folded) == 2 && isASCIILower(folded[0]) && isASCIILower(folded[1]) {
		return folded
	}
	if code, ok := countryMap[folded]; ok {
		return code
	}
	return ""
}

var brStates = map[string]string{
	"acre": "ac", "alagoas": "al", "amapa": "ap", "amazonas": "am",
	"bahia": "ba", "ceara": "ce", "distrito federal": "df", "espirito santo": "es",
	"goias": "go", "maranhao": "ma", "mato grosso": "mt", "mato grosso do sul": "ms",
	"minas gerais": "mg", "para": "pa", "paraiba": "pb", "parana": "pr",
	"pernambuco": "pe", "piaui": "pi", "rio de janeiro": "rj", "rio grande do norte": "rn",
	"rio grande do sul": "rs", "rondonia": "ro", "roraima": "rr", "santa catarina": "sc",
	"sao paulo": "sp", "sergipe": "se", "tocantins": "to",
}

var usStates = map[string]string{
	"alabama": "al", "alaska": "ak", "arizona": "az", "arkansas": "ar", "california": "ca",
	"colorado": "co", "connecticut": "ct", "delaware": "de", "florida": "fl", "georgia": "ga",
	"hawaii": "hi", "idaho": "id", "illinois": "il", "indiana": "in", "iowa": "ia",
	"kansas": "ks", "kentucky": "ky", "louisiana": "la", "maine": "me", "maryland": "md",
	"massachusetts": "ma", "michigan": "mi", "minnesota": "mn", "mississippi": "ms",
	"missouri": "mo", "montana": "mt", "nebraska": "ne", "nevada": "nv",
	"new hampshire": "nh", "new jersey": "nj", "new mexico": "nm", "new york": "ny",
	"north carolina": "nc", "north dakota": "nd", "ohio": "oh", "oklahoma": "ok",
	"oregon": "or", "pennsylvania": "pa", "rhode island": "ri", "south carolina": "sc",
	"south dakota": "sd", "tennessee": "tn", "texas": "tx", "utah": "ut",
	"vermont": "vt", "virginia": "va", "washington": "wa", "west virginia": "wv",
	"wisconsin": "wi", "wyoming": "wy", "district of columbia": "dc",
}

var caProvinces = map[string]string{
	"ontario": "on", "quebec": "qc", "british columbia": "bc", "alberta": "ab",
	"manitoba": "mb", "saskatchewan": "sk", "nova scotia": "ns", "new brunswick": "nb",
	"newfoundland and labrador": "nl", "prince edward island": "pe",
	"northwest territories": "nt", "yukon": "yt", "nunavut": "nu",
}

// NormalizeStateISO devolve o código ANSI/ISO lowercase de 2 letras (BR/EUA/CA) ou o nome normalizado [a-z] sem truncar.
func NormalizeStateISO(s string) string {
	raw := strings.ToLower(strings.TrimSpace(s))
	if raw == "" {
		return ""
	}
	if IsSHA256Hex(raw) {
		return raw
	}
	folded := strings.Join(strings.Fields(stripAccents(raw)), " ")
	if _, bad := bogusLocationSet[folded]; bad {
		return ""
	}
	if len(folded) == 5 && folded[2] == '-' && isASCIILower(folded[0]) && isASCIILower(folded[1]) && isASCIILower(folded[3]) && isASCIILower(folded[4]) {
		return folded[3:5]
	}
	if len(folded) == 2 && isASCIILower(folded[0]) && isASCIILower(folded[1]) {
		return folded
	}
	if code, ok := brStates[folded]; ok {
		return code
	}
	if code, ok := usStates[folded]; ok {
		return code
	}
	if code, ok := caProvinces[folded]; ok {
		return code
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

func isASCIILower(b byte) bool {
	return b >= 'a' && b <= 'z'
}
