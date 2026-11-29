package handlers

import (
	"bytes"
	"encoding/json"
	"strings"
)

// caktoItem representa um pedido individual da Cakto (modo individual ou empilhado).
type caktoItem struct {
	ID            string `json:"id"`
	Amount        any    `json:"amount"`
	BaseAmount    any    `json:"baseAmount"`
	Status        string `json:"status"`
	Currency      string `json:"currency"`
	Type          string `json:"type"`
	OfferType     string `json:"offer_type"`
	ParentOrder   any    `json:"parent_order"`
	RefundedAt    string `json:"refundedAt"`
	ChargedbackAt string `json:"chargedbackAt"`
	RefundReason  string `json:"refund_reason"`
	Customer      struct {
		Name    string `json:"name"`
		Email   string `json:"email"`
		Phone   string `json:"phone"`
		Address *struct {
			City    string `json:"city"`
			State   string `json:"state"`
			Zipcode string `json:"zipcode"`
			Country string `json:"country"`
		} `json:"address"`
	} `json:"customer"`
	Product struct {
		ID   any    `json:"id"`
		Name string `json:"name"`
	} `json:"product"`
	Offer struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Price    any    `json:"price"`
		Currency string `json:"currency"`
	} `json:"offer"`
	FBC         string          `json:"fbc"`
	FBP         string          `json:"fbp"`
	SCK         string          `json:"sck"`
	SRC         string          `json:"src"`
	UTMSource   string          `json:"utm_source"`
	UTMTerm     string          `json:"utm_term"`
	UTMMedium   string          `json:"utm_medium"`
	UTMContent  string          `json:"utm_content"`
	UTMCampaign string          `json:"utm_campaign"`
	RawItem     json.RawMessage `json:"-"`
}

type caktoPayload struct {
	Event  string      `json:"event"`
	Secret string      `json:"secret"`
	Data   []caktoItem `json:"-"`
}

func (p *caktoPayload) UnmarshalJSON(data []byte) error {
	type alias struct {
		Event  string          `json:"event"`
		Secret string          `json:"secret"`
		Data   json.RawMessage `json:"data"`
	}
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.Event = raw.Event
	p.Secret = raw.Secret
	items, err := parseCaktoDataField(raw.Data)
	if err != nil {
		return err
	}
	p.Data = items
	return nil
}

func parseCaktoDataField(rawData json.RawMessage) ([]caktoItem, error) {
	trimmed := bytes.TrimSpace(rawData)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	switch trimmed[0] {
	case '[':
		return decodeCaktoItemArray(trimmed)
	case '{':
		// Suporta também envelope empilhado data.items ou data.orders
		var wrapper struct {
			Items  json.RawMessage `json:"items"`
			Orders json.RawMessage `json:"orders"`
		}
		if json.Unmarshal(trimmed, &wrapper) == nil {
			if len(bytes.TrimSpace(wrapper.Orders)) > 0 && bytes.TrimSpace(wrapper.Orders)[0] == '[' {
				return decodeCaktoItemArray(wrapper.Orders)
			}
			if len(bytes.TrimSpace(wrapper.Items)) > 0 && bytes.TrimSpace(wrapper.Items)[0] == '[' {
				return decodeCaktoItemArray(wrapper.Items)
			}
		}
		item, err := decodeCaktoSingleItem(trimmed)
		if err != nil {
			return nil, err
		}
		return []caktoItem{item}, nil
	default:
		return nil, nil
	}
}

func decodeCaktoSingleItem(raw []byte) (caktoItem, error) {
	var item caktoItem
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&item); err != nil {
		return item, err
	}
	item.RawItem = append(json.RawMessage(nil), raw...)
	return item, nil
}

func decodeCaktoItemArray(raw []byte) ([]caktoItem, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(raw, &raws); err != nil {
		return nil, err
	}
	items := make([]caktoItem, 0, len(raws))
	for _, r := range raws {
		it, err := decodeCaktoSingleItem(r)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, nil
}

// parseCaktoEnvelopes aceita modo individual ({event, secret, data: {}}),
// empilhado em data ({event, secret, data: [...]}), empilhado em events ({events: [...]})
// e array na raiz ([{event, secret, data: {...}}, ...] ou [{id, status, ...}]).
func parseCaktoEnvelopes(raw []byte) ([]caktoPayload, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var raws []json.RawMessage
		if err := json.Unmarshal(trimmed, &raws); err != nil {
			return nil, err
		}
		out := make([]caktoPayload, 0, len(raws))
		for _, elem := range raws {
			var probe struct {
				Event string          `json:"event"`
				Data  json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(elem, &probe); err != nil {
				return nil, err
			}
			if probe.Event != "" || len(bytes.TrimSpace(probe.Data)) > 0 {
				var env caktoPayload
				if err := json.Unmarshal(elem, &env); err != nil {
					return nil, err
				}
				out = append(out, env)
			} else {
				it, err := decodeCaktoSingleItem(elem)
				if err != nil {
					return nil, err
				}
				out = append(out, caktoPayload{Data: []caktoItem{it}})
			}
		}
		return out, nil
	}

	var multi struct {
		Secret string         `json:"secret"`
		Events []caktoPayload `json:"events"`
	}
	if json.Unmarshal(trimmed, &multi) == nil && len(multi.Events) > 0 {
		for i := range multi.Events {
			if multi.Events[i].Secret == "" {
				multi.Events[i].Secret = multi.Secret
			}
		}
		return multi.Events, nil
	}

	var single caktoPayload
	if err := json.Unmarshal(trimmed, &single); err != nil {
		return nil, err
	}
	return []caktoPayload{single}, nil
}

func stripCaktoSigPrefix(sig string) string {
	s := strings.TrimSpace(sig)
	if strings.HasPrefix(strings.ToLower(s), "v1=") {
		return strings.TrimSpace(s[3:])
	}
	return s
}
