package waha

import (
	"net/url"
	"strings"
)

type SessionMe struct {
	ID       string `json:"id"`
	LID      string `json:"lid"`
	JID      string `json:"jid"`
	PushName string `json:"pushName"`
}

type SessionConfig struct {
	Webhooks []WebhookConfig `json:"webhooks,omitempty"`
	Ignore   *IgnoreConfig   `json:"ignore,omitempty"`
	Noweb    *NowebConfig    `json:"noweb,omitempty"`
}

type WebhookRetries struct {
	DelaySeconds int    `json:"delaySeconds"`
	Attempts     int    `json:"attempts"`
	Policy       string `json:"policy"`
}

type WebhookConfig struct {
	URL     string          `json:"url"`
	Events  []string        `json:"events"`
	Retries *WebhookRetries `json:"retries,omitempty"`
}

type IgnoreConfig struct {
	Status    bool `json:"status"`
	Groups    bool `json:"groups"`
	Channels  bool `json:"channels"`
	Broadcast bool `json:"broadcast"`
}

type NowebStoreConfig struct {
	Enabled  bool `json:"enabled"`
	FullSync bool `json:"fullSync"`
}

type NowebConfig struct {
	MarkOnline bool              `json:"markOnline"`
	Store      *NowebStoreConfig `json:"store,omitempty"`
}

type SessionInfo struct {
	Name   string         `json:"name"`
	Status string         `json:"status"`
	Me     *SessionMe     `json:"me,omitempty"`
	Config *SessionConfig `json:"config,omitempty"`
}

// NormalizeBaseURL remove sufixos de painel/docs (/dashboard, /swagger, /api) e adiciona https:// se omitido.
func NormalizeBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + strings.TrimLeft(trimmed, "/")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(strings.TrimSpace(raw), "/")
	}
	path := strings.TrimRight(u.Path, "/")
	lower := strings.ToLower(path)
	for _, seg := range []string{"/dashboard", "/swagger", "/docs", "/api"} {
		if idx := strings.Index(lower, seg); idx >= 0 {
			after := idx + len(seg)
			if after == len(lower) || lower[after] == '/' {
				path = strings.TrimRight(path[:idx], "/")
				break
			}
		}
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

func defaultWebhookConfig(webhookURL string) WebhookConfig {
	return WebhookConfig{
		URL:    strings.TrimSpace(webhookURL),
		Events: DefaultWebhookEvents,
		Retries: &WebhookRetries{
			DelaySeconds: 2,
			Attempts:     3,
			Policy:       "linear",
		},
	}
}

func defaultSessionConfig(webhookURL string) SessionConfig {
	cfg := SessionConfig{
		Ignore: &IgnoreConfig{
			Status:    true,
			Groups:    true,
			Channels:  true,
			Broadcast: true,
		},
		Noweb: &NowebConfig{
			MarkOnline: false,
			Store: &NowebStoreConfig{
				Enabled:  true,
				FullSync: false,
			},
		},
	}
	if strings.TrimSpace(webhookURL) != "" {
		cfg.Webhooks = []WebhookConfig{defaultWebhookConfig(webhookURL)}
	}
	return cfg
}

func webhookHasRequiredEvents(events []string) bool {
	if len(events) == 0 {
		return false
	}
	present := make(map[string]bool, len(events))
	for _, ev := range events {
		present[strings.ToLower(strings.TrimSpace(ev))] = true
	}
	for _, req := range DefaultWebhookEvents {
		if !present[strings.ToLower(req)] {
			return false
		}
	}
	return true
}

func needsWebhookMerge(cfg *SessionConfig, webhookURL string) bool {
	target := strings.TrimSpace(webhookURL)
	if target == "" {
		return false
	}
	if cfg == nil {
		return true
	}
	for _, wh := range cfg.Webhooks {
		if strings.TrimSpace(wh.URL) == target && webhookHasRequiredEvents(wh.Events) {
			return false
		}
	}
	return true
}

func mergeSessionConfig(cur *SessionConfig, webhookURL string) SessionConfig {
	out := defaultSessionConfig(webhookURL)
	if cur == nil {
		return out
	}
	if cur.Noweb != nil && cur.Noweb.Store != nil && cur.Noweb.Store.Enabled {
		out.Noweb = cur.Noweb
	}
	target := strings.TrimSpace(webhookURL)
	merged := make([]WebhookConfig, 0, len(cur.Webhooks)+1)
	for _, wh := range cur.Webhooks {
		if strings.TrimSpace(wh.URL) != "" && strings.TrimSpace(wh.URL) != target {
			merged = append(merged, wh)
		}
	}
	if target != "" {
		merged = append(merged, defaultWebhookConfig(target))
	}
	out.Webhooks = merged
	return out
}
