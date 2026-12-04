package util

import "testing"

func TestNormalizeCity_MetaStrictASCIIAndNFD(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"São José dos Campos", "saojosedoscampos"},
		{"Sa\u0303o Jose\u0301", "saojose"},
		{"Wrocław", "wroclaw"},
		{"St. Louis - MO 123", "stlouismo"},
		{"O'Fallon", "ofallon"},
		{"null", ""},
		{"undefined", ""},
		{"N/A", ""},
		{"Não Informado", ""},
		{"x", ""},
	}
	for _, tc := range cases {
		if got := NormalizeCity(tc.in); got != tc.want {
			t.Errorf("NormalizeCity(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeStateISO_InternationalAndPlaceholders(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"BR-SP", "sp"},
		{"US-NY", "ny"},
		{"Ontario", "on"},
		{"British Columbia", "bc"},
		{"Lisboa", "lisboa"},
		{"Buenos Aires", "buenosaires"},
		{"null", ""},
		{"undefined", ""},
		{"N/A", ""},
		{"desconhecido", ""},
		{"11", ""},
	}
	for _, tc := range cases {
		if got := NormalizeStateISO(tc.in); got != tc.want {
			t.Errorf("NormalizeStateISO(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeCountry_Alpha3AndPlaceholders(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"BRA", "br"},
		{"PRT", "pt"},
		{"USA", "us"},
		{"ARG", "ar"},
		{"null", ""},
		{"N/A", ""},
		{"XX", ""},
	}
	for _, tc := range cases {
		if got := NormalizeCountry(tc.in); got != tc.want {
			t.Errorf("NormalizeCountry(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeMetaZip(t *testing.T) {
	cases := []struct {
		zip     string
		country string
		want    string
	}{
		{"01310-100", "BR", "01310"},
		{"01310-000", "BR", "01310"},
		{"01310100", "BR", "01310100"},
		{"90210-1234", "US", "90210"},
		{"902101234", "US", "90210"},
		{"SW1A 1AA", "GB", "sw1a1aa"},
		{"4000-008", "PT", "4000"},
		{"00000-000", "BR", ""},
		{"00000000", "BR", ""},
		{"1", "BR", ""},
		{"null", "BR", ""},
	}
	for _, tc := range cases {
		if got := NormalizeMetaZip(tc.zip, tc.country); got != tc.want {
			t.Errorf("NormalizeMetaZip(%q, %q) = %q, want %q", tc.zip, tc.country, got, tc.want)
		}
	}
}

func TestNormalizeEmailAndExternalID(t *testing.T) {
	if got := NormalizeEmail("  Joao.Silva+Meta@Empresa.COM.BR. "); got != "joao.silva+meta@empresa.com.br" {
		t.Fatalf("NormalizeEmail valid got %q", got)
	}
	for _, bad := range []string{"null", "undefined", "sem@email.com", "null@dominio.com", "invalido", "a@b"} {
		if got := NormalizeEmail(bad); got != "" {
			t.Errorf("NormalizeEmail(%q) = %q, want empty", bad, got)
		}
	}
	if got := NormalizeExternalID("  U3CMF70U5X "); got != "u3cmf70u5x" {
		t.Fatalf("NormalizeExternalID got %q, want u3cmf70u5x", got)
	}
	if got := NormalizeExternalID("undefined"); got != "" {
		t.Fatalf("NormalizeExternalID(undefined) got %q, want empty", got)
	}
}

func TestSplitAndNormalizePersonName(t *testing.T) {
	fn, ln := SplitAndNormalizePersonName("Dr. João Carlos da Silva", "")
	if fn != "joao" || ln != "silva" {
		t.Fatalf("expected (joao, silva), got (%q, %q)", fn, ln)
	}
	fn, ln = SplitAndNormalizePersonName("Dra. Ana Paula", "da Silva")
	if fn != "anapaula" || ln != "dasilva" {
		t.Fatalf("expected (anapaula, dasilva), got (%q, %q)", fn, ln)
	}
	for _, placeholder := range []string{"Visitante", "Lead", "Cliente", "+55 11 99999-8888", "null"} {
		fn, ln = SplitAndNormalizePersonName(placeholder, "")
		if fn != "" || ln != "" {
			t.Fatalf("placeholder %q must return empty, got (%q, %q)", placeholder, fn, ln)
		}
	}
}

func TestSanitizePublicClientIPAndUA(t *testing.T) {
	for _, priv := range []string{"127.0.0.1", "10.0.0.5", "172.18.0.2", "192.168.1.1", "100.64.1.2", "::1", "0.0.0.0", "invalid"} {
		if got := SanitizePublicClientIP(priv); got != "" {
			t.Errorf("SanitizePublicClientIP(%q) = %q, want empty", priv, got)
		}
	}
	if got := SanitizePublicClientIP("189.40.10.20:54321"); got != "189.40.10.20" {
		t.Fatalf("expected port stripped to 189.40.10.20, got %q", got)
	}
	if got := SanitizePublicClientIP("2804:14d:5c80::1"); got != "2804:14d:5c80::1" {
		t.Fatalf("expected valid IPv6 preserved, got %q", got)
	}
	for _, srvUA := range []string{"axios/1.7.2", "Go-http-client/1.1", "curl/8.4.0", "python-requests/2.31", "undefined", "short"} {
		if got := SanitizeClientUserAgent(srvUA); got != "" {
			t.Errorf("SanitizeClientUserAgent(%q) = %q, want empty", srvUA, got)
		}
	}
	browserUA := "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15"
	if got := SanitizeClientUserAgent(browserUA); got != browserUA {
		t.Fatalf("expected browser UA preserved, got %q", got)
	}
}
