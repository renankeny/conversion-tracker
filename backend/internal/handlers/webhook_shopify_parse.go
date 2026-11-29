package handlers

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type shopifyAddress struct {
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Phone        string `json:"phone"`
	City         string `json:"city"`
	ProvinceCode string `json:"province_code"`
	Province     string `json:"province"`
	CountryCode  string `json:"country_code"`
	Zip          string `json:"zip"`
}

type shopifyOrderPayload struct {
	ID              any             `json:"id"`
	OrderID         any             `json:"order_id"`
	OrderNumber     any             `json:"order_number"`
	Name            string          `json:"name"`
	Email           string          `json:"email"`
	ContactEmail    string          `json:"contact_email"`
	Phone           string          `json:"phone"`
	Currency        string          `json:"currency"`
	TotalPrice      any             `json:"total_price"`
	SubtotalPrice   any             `json:"subtotal_price"`
	FinancialStatus string          `json:"financial_status"`
	CancelReason    string          `json:"cancel_reason"`
	Note            string          `json:"note"`
	LandingSite     string          `json:"landing_site"`
	OrderStatusURL  string          `json:"order_status_url"`
	ClientDetails   struct {
		BrowserIP string `json:"browser_ip"`
		UserAgent string `json:"user_agent"`
	} `json:"client_details"`
	Customer struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	} `json:"customer"`
	ShippingAddress *shopifyAddress `json:"shipping_address"`
	BillingAddress  *shopifyAddress `json:"billing_address"`
	LineItems       []struct {
		ProductID any    `json:"product_id"`
		VariantID any    `json:"variant_id"`
		Title     string `json:"title"`
		Name      string `json:"name"`
	} `json:"line_items"`
	Transactions []struct {
		Amount   any    `json:"amount"`
		Currency string `json:"currency"`
		Kind     string `json:"kind"`
	} `json:"transactions"`
	RefundLineItems []struct {
		Subtotal any `json:"subtotal"`
		LineItem struct {
			ProductID any    `json:"product_id"`
			Title     string `json:"title"`
		} `json:"line_item"`
	} `json:"refund_line_items"`
}

func extractShopifyAmountAndCurrency(p shopifyOrderPayload, topic string) (float64, string) {
	val := shopifyAnyFloat(p.TotalPrice)
	if val <= 0 {
		val = shopifyAnyFloat(p.SubtotalPrice)
	}
	currency := strings.TrimSpace(p.Currency)
	if topic != "refunds/create" {
		return val, currency
	}
	var sum float64
	for _, tx := range p.Transactions {
		if tx.Kind == "" || strings.EqualFold(tx.Kind, "refund") {
			sum += shopifyAnyFloat(tx.Amount)
			if currency == "" && tx.Currency != "" {
				currency = tx.Currency
			}
		}
	}
	if sum <= 0 {
		for _, rl := range p.RefundLineItems {
			sum += shopifyAnyFloat(rl.Subtotal)
		}
	}
	if sum > 0 {
		val = sum
	}
	return val, currency
}

func extractShopifyProducts(p shopifyOrderPayload) ([]string, []string) {
	ids, names := make([]string, 0, len(p.LineItems)), make([]string, 0, len(p.LineItems))
	for _, li := range p.LineItems {
		if id := util.FirstNonEmpty(shopifyAnyStr(li.ProductID), shopifyAnyStr(li.VariantID)); id != "" {
			ids = append(ids, id)
		}
		if nm := util.FirstNonEmpty(strings.TrimSpace(li.Title), strings.TrimSpace(li.Name)); nm != "" {
			names = append(names, nm)
		}
	}
	if len(ids) == 0 && len(p.RefundLineItems) > 0 {
		for _, rl := range p.RefundLineItems {
			if id := shopifyAnyStr(rl.LineItem.ProductID); id != "" {
				ids = append(ids, id)
			}
			if nm := strings.TrimSpace(rl.LineItem.Title); nm != "" {
				names = append(names, nm)
			}
		}
	}
	return ids, names
}

func parseShopifyLanding(raw string) (extID, src, med, camp, cont, term, gclid, ttclid string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return
	}
	q := u.Query()
	extID = strings.TrimSpace(q.Get("_tf_uid"))
	src, med = strings.TrimSpace(q.Get("utm_source")), strings.TrimSpace(q.Get("utm_medium"))
	camp, cont, term = strings.TrimSpace(q.Get("utm_campaign")), strings.TrimSpace(q.Get("utm_content")), strings.TrimSpace(q.Get("utm_term"))
	gclid, ttclid = strings.TrimSpace(q.Get("gclid")), strings.TrimSpace(q.Get("ttclid"))
	return
}

func addrField(a *shopifyAddress, fn func(*shopifyAddress) string) string {
	if a == nil {
		return ""
	}
	return strings.TrimSpace(fn(a))
}

func shopifyAnyStr(v any) string {
	switch x := v.(type) {
	case json.Number:
		return strings.TrimSpace(x.String())
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x != 0 {
			return strconv.FormatInt(int64(x), 10)
		}
	case int64:
		if x != 0 {
			return strconv.FormatInt(x, 10)
		}
	}
	return ""
}

func shopifyAnyFloat(v any) float64 {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(x), ",", "."), 64)
		return f
	case float64:
		return x
	}
	return 0
}
