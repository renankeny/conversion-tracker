package evolution

import "testing"

func TestInstanceInfoIsReconnecting(t *testing.T) {
	var nilInfo *InstanceInfo
	if nilInfo.IsReconnecting() {
		t.Fatal("expected nil InstanceInfo not to be reconnecting")
	}
	if !(&InstanceInfo{DisconnectReason: "Reconnecting"}).IsReconnecting() {
		t.Fatal("expected Reconnecting to be detected")
	}
	if !(&InstanceInfo{DisconnectReason: " reconnecting "}).IsReconnecting() {
		t.Fatal("expected case-insensitive Reconnecting to be detected")
	}
	if (&InstanceInfo{DisconnectReason: "401"}).IsReconnecting() {
		t.Fatal("expected 401 not to be reconnecting")
	}
}

func TestDisconnectReasonClassification(t *testing.T) {
	transient := []string{"", "Reconnecting", "Logged out", "Disconnected emitted because the websocket is closed by the server."}
	for _, r := range transient {
		if IsPermanentLogoutReason(r) || IsPermanentDisconnectReason(r) {
			t.Fatalf("expected %q to be treated as non-permanent", r)
		}
	}

	logouts := []string{"401", "401: logged out", "user_logout", "LoggedOut", "logged_out", "MainDeviceGone", "logged out from another device"}
	for _, r := range logouts {
		if !IsPermanentLogoutReason(r) || !IsPermanentDisconnectReason(r) {
			t.Fatalf("expected %q to be classified as permanent logout", r)
		}
	}

	nonLogoutPerms := []string{"403", "406", "banned", "forbidden", "outdated"}
	for _, r := range nonLogoutPerms {
		if IsPermanentLogoutReason(r) {
			t.Fatalf("expected %q not to be classified as logout", r)
		}
		if !IsPermanentDisconnectReason(r) {
			t.Fatalf("expected %q to be classified as permanent disconnect", r)
		}
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://evo.example.com/manager":                 "https://evo.example.com",
		"https://evo.example.com/manager/":                "https://evo.example.com",
		"https://evo.example.com/manager/instances?a=1#x": "https://evo.example.com",
		"https://evo.example.com/swagger/index.html":      "https://evo.example.com",
		"https://evo.example.com/health":                  "https://evo.example.com",
		"https://evo.example.com/server/ok":               "https://evo.example.com",
		"https://evo.example.com/instance/all":            "https://evo.example.com",
		"evo.example.com/manager/":                        "https://evo.example.com",
		"https://proxy.example.com/evo/manager":           "https://proxy.example.com/evo",
		"http://localhost:8080/":                          "http://localhost:8080",
	}
	for in, want := range cases {
		if got := NormalizeBaseURL(in); got != want {
			t.Fatalf("NormalizeBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}
