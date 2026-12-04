package meta

import (
	"encoding/json"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

func TestBuildCAPIPayload_BusinessMessagingLeadMapsToLeadSubmitted(t *testing.T) {
	raw, err := BuildCAPIPayload(domain.SendEventInput{
		EventName:        domain.EventLead,
		EventID:          "evt-1",
		EventTime:        1700000000,
		ActionSource:     "business_messaging",
		MessagingChannel: "whatsapp",
		CtwaClid:         "ctwa_abc",
		PageID:           "12345",
		Phone:            "5511999998888",
	}, "", "")
	if err != nil {
		t.Fatalf("BuildCAPIPayload error: %v", err)
	}

	var parsed struct {
		Data []struct {
			EventName    string `json:"event_name"`
			ActionSource string `json:"action_source"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data) != 1 {
		t.Fatalf("unexpected payload: %s", string(raw))
	}
	if parsed.Data[0].EventName != domain.EventLeadSubmitted {
		t.Fatalf("expected %q for business_messaging, got %q", domain.EventLeadSubmitted, parsed.Data[0].EventName)
	}

	webRaw, err := BuildCAPIPayload(domain.SendEventInput{
		EventName:    domain.EventLead,
		EventID:      "evt-2",
		EventTime:    1700000000,
		ActionSource: "website",
		SourceURL:    "https://lp.example.com",
	}, "", "")
	if err != nil {
		t.Fatalf("BuildCAPIPayload web error: %v", err)
	}
	if err := json.Unmarshal(webRaw, &parsed); err != nil || len(parsed.Data) != 1 {
		t.Fatalf("unexpected web payload: %s", string(webRaw))
	}
	if parsed.Data[0].EventName != domain.EventLead {
		t.Fatalf("expected %q for website, got %q", domain.EventLead, parsed.Data[0].EventName)
	}

	ctwaRaw, err := BuildCAPIPayload(domain.SendEventInput{
		EventName: domain.EventLead,
		EventID:   "evt-3",
		EventTime: 1700000000,
		CtwaClid:  "ctwa_auto_map",
		PageID:    "1078850378653366",
		Phone:     "5511999998888",
	}, "", "")
	if err != nil {
		t.Fatalf("BuildCAPIPayload ctwa error: %v", err)
	}
	if err := json.Unmarshal(ctwaRaw, &parsed); err != nil || len(parsed.Data) != 1 {
		t.Fatalf("unexpected ctwa payload: %s", string(ctwaRaw))
	}
	if parsed.Data[0].EventName != domain.EventLeadSubmitted {
		t.Fatalf("expected %q for ctwa with CtwaClid, got %q", domain.EventLeadSubmitted, parsed.Data[0].EventName)
	}
	if parsed.Data[0].ActionSource != "business_messaging" {
		t.Fatalf("expected %q action_source for ctwa with CtwaClid, got %q", "business_messaging", parsed.Data[0].ActionSource)
	}
}

func TestBuildCAPIPayload_StrictMetaNormalizationAndParity(t *testing.T) {
	val := 197.999
	raw, err := BuildCAPIPayload(domain.SendEventInput{
		EventName:       domain.EventPurchase,
		EventID:         "ord-999",
		EventTime:       1700000000000,
		ActionSource:    "website",
		SourceURL:       "https://loja.exemplo.com/obrigado",
		ExternalID:      "U3CMF70U5X",
		FirstName:       "Dr. João Carlos da Silva",
		Email:           "  Cliente+Meta@Exemplo.COM.BR. ",
		Phone:           "(11) 98888-7777",
		City:            "São José dos Campos",
		State:           "BR-SP",
		PostalCode:      "01310-100",
		Country:         "BRA",
		ClientIP:        "172.18.0.5",
		ClientUserAgent: "axios/1.7.0",
		FBP:             "fb.1.1700000000.987654321",
		FBC:             "fb.1.1700000000000.IwARCaseSensitive99",
		Value:           &val,
		Currency:        "brl",
	}, "", "")
	if err != nil {
		t.Fatalf("BuildCAPIPayload error: %v", err)
	}

	var parsed struct {
		Data []struct {
			EventTime  int64          `json:"event_time"`
			UserData   map[string]any `json:"user_data"`
			CustomData map[string]any `json:"custom_data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data) != 1 {
		t.Fatalf("unmarshal payload: %v / %s", err, string(raw))
	}
	ev := parsed.Data[0]
	if ev.EventTime != 1700000000 {
		t.Fatalf("expected ms timestamp converted to 1700000000, got %d", ev.EventTime)
	}

	assertHashedField := func(key, plain string) {
		t.Helper()
		arr, ok := ev.UserData[key].([]any)
		if !ok || len(arr) != 1 {
			t.Fatalf("missing user_data.%s in %+v", key, ev.UserData)
		}
		want := util.SHA256Hex(plain)
		if arr[0] != want {
			t.Fatalf("user_data.%s = %v, want sha256(%q)=%s", key, arr[0], plain, want)
		}
	}

	assertHashedField("external_id", "u3cmf70u5x")
	assertHashedField("fn", "joao")
	assertHashedField("ln", "silva")
	assertHashedField("em", "cliente+meta@exemplo.com.br")
	assertHashedField("ph", "5511988887777")
	assertHashedField("ct", "saojosedoscampos")
	assertHashedField("st", "sp")
	assertHashedField("zp", "01310")
	assertHashedField("country", "br")

	if _, exists := ev.UserData["client_ip_address"]; exists {
		t.Fatal("private Docker IP must not be sent in client_ip_address")
	}
	if _, exists := ev.UserData["client_user_agent"]; exists {
		t.Fatal("axios server user-agent must not be sent in client_user_agent")
	}
	if gotFBP, _ := ev.UserData["fbp"].(string); gotFBP != "fb.1.1700000000000.987654321" {
		t.Fatalf("expected 10-digit fbp timestamp upgraded to ms, got %q", gotFBP)
	}
	if gotFBC, _ := ev.UserData["fbc"].(string); gotFBC != "fb.1.1700000000000.IwARCaseSensitive99" {
		t.Fatalf("expected case-sensitive fbc preserved, got %q", gotFBC)
	}
	if gotVal, _ := ev.CustomData["value"].(float64); gotVal != 198 {
		t.Fatalf("expected rounded value 198, got %v", gotVal)
	}
}

func TestBuildCAPIPayload_BusinessMessagingStripsWebCookiesAndForeignState(t *testing.T) {
	p := buildParsed(t, domain.SendEventInput{
		EventName:    domain.EventLead,
		EventID:      "evt-msg-clean",
		EventTime:    1700000000,
		ActionSource: "business_messaging",
		CtwaClid:     "ctwa_xyz",
		PageID:       "998877",
		State:        "Lisboa",
		Country:      "PRT",
		FBP:          "fb.1.1700000000123.555555",
		FBC:          "fb.1.1700000000123.IwARabcdef123456",
	})
	ud := p.Data[0].UserData
	if _, ok := ud["fbp"]; ok {
		t.Fatal("fbp must not be sent on business_messaging events")
	}
	if _, ok := ud["fbc"]; ok {
		t.Fatal("fbc must not be sent on business_messaging events")
	}
	stArr, ok := ud["st"].([]any)
	if !ok || len(stArr) != 1 || stArr[0] != util.SHA256Hex("lisboa") {
		t.Fatalf("expected foreign state Lisboa hashed as 'lisboa', got %+v", ud["st"])
	}
}

