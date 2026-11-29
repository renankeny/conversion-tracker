package ga4

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

var ErrEventNotMapped = fmt.Errorf("event not mapped")

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

type Payload struct {
	ClientID        string  `json:"client_id"`
	UserID          string  `json:"user_id,omitempty"`
	TimestampMicros int64   `json:"timestamp_micros,omitempty"`
	Events          []Event `json:"events"`
}

type Event struct {
	Name   string         `json:"name"`
	Params map[string]any `json:"params,omitempty"`
}

type SendResult struct {
	StatusCode  int
	Body        string
	RequestBody string
	Err         error
}

// SendEvents envia o evento para o Measurement Protocol do GA4.
func (c *Client) SendEvents(ctx context.Context, apiSecret, measurementID string, input *domain.SendEventInput) SendResult {
	if input.GA4ClientID == "" {
		return SendResult{Err: fmt.Errorf("ga4_client_id is required")}
	}

	ga4EventName := mapEventName(input.EventName)
	if ga4EventName == "" {
		return SendResult{Err: ErrEventNotMapped}
	}

	params := map[string]any{
		"engagement_time_msec": 100,
	}

	if input.GA4SessionID != "" {
		if sid, err := strconv.ParseInt(input.GA4SessionID, 10, 64); err == nil {
			params["session_id"] = sid
		} else {
			params["session_id"] = input.GA4SessionID
		}
	}

	if input.Value != nil {
		params["value"] = *input.Value
	}
	if input.Currency != "" {
		params["currency"] = input.Currency
	} else if input.Value != nil {
		params["currency"] = "BRL"
	}

	if input.OrderID != "" {
		params["transaction_id"] = input.OrderID
	} else if ga4EventName == "purchase" && input.EventID != "" {
		params["transaction_id"] = input.EventID
	}

	if items := buildGA4Items(input); len(items) > 0 {
		params["items"] = items
	}

	payload := Payload{
		ClientID: input.GA4ClientID,
		UserID:   input.ExternalID,
		Events: []Event{
			{
				Name:   ga4EventName,
				Params: params,
			},
		},
	}
	if input.EventTime > 0 && time.Since(time.Unix(input.EventTime, 0)) < 72*time.Hour {
		payload.TimestampMicros = input.EventTime * 1_000_000
	}

	bodyJSON, err := json.Marshal(payload)
	if err != nil {
		return SendResult{Err: err}
	}
	requestBody := string(bodyJSON)

	url := fmt.Sprintf("https://www.google-analytics.com/mp/collect?measurement_id=%s&api_secret=%s", measurementID, apiSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyJSON))
	if err != nil {
		return SendResult{
			RequestBody: requestBody,
			Err:         fmt.Errorf("ga4 build request failed: %s", util.RedactSecrets(err.Error())),
		}
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return SendResult{
			RequestBody: requestBody,
			Err:         fmt.Errorf("ga4 request failed: %s", util.RedactSecrets(err.Error())),
		}
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return SendResult{
			StatusCode:  resp.StatusCode,
			Body:        string(respBody),
			RequestBody: requestBody,
		}
	}

	return SendResult{
		StatusCode:  resp.StatusCode,
		Body:        string(respBody),
		RequestBody: requestBody,
		Err:         fmt.Errorf("ga4 returned status %d", resp.StatusCode),
	}
}

func buildGA4Items(input *domain.SendEventInput) []map[string]any {
	if input == nil || (strings.TrimSpace(input.ContentID) == "" && strings.TrimSpace(input.ContentName) == "") {
		return nil
	}
	ids := splitTrimCSV(input.ContentID)
	names := splitTrimCSV(input.ContentName)
	count := len(ids)
	if len(names) > count {
		count = len(names)
	}
	items := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		item := map[string]any{}
		if i < len(ids) && ids[i] != "" {
			item["item_id"] = ids[i]
		}
		if i < len(names) && names[i] != "" {
			item["item_name"] = names[i]
		} else if len(names) == 1 && names[0] != "" {
			item["item_name"] = names[0]
		}
		if count == 1 && input.NumItems != nil && *input.NumItems > 0 {
			item["quantity"] = *input.NumItems
		}
		if len(item) > 0 {
			items = append(items, item)
		}
	}
	return items
}

func splitTrimCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
