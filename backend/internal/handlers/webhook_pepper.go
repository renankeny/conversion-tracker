package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// pepperTransaction aceita tanto string ("txn_123", v1) quanto objeto (v2) no campo transaction.
type pepperTransaction struct {
	ID            string
	Hash          string
	Status        string
	PaymentStatus string
	Amount        any
	AmountLiquid  any
	PaymentMethod string
}

func (t *pepperTransaction) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		t.ID = strings.TrimSpace(s)
		return nil
	}
	var obj struct {
		ID            any    `json:"id"`
		Hash          string `json:"hash"`
		Status        string `json:"status"`
		PaymentStatus string `json:"payment_status"`
		Amount        any    `json:"amount"`
		AmountLiquid  any    `json:"amount_liquid"`
		PaymentMethod string `json:"payment_method"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&obj) == nil {
		t.ID = anyString(obj.ID)
		t.Hash = strings.TrimSpace(obj.Hash)
		t.Status = strings.TrimSpace(obj.Status)
		t.PaymentStatus = strings.TrimSpace(obj.PaymentStatus)
		t.Amount = obj.Amount
		t.AmountLiquid = obj.AmountLiquid
		t.PaymentMethod = strings.TrimSpace(obj.PaymentMethod)
	}
	return nil
}

type pepperItem struct {
	ID            any    `json:"id"`
	ProductID     any    `json:"product_id"`
	Hash          string `json:"hash"`
	Title         string `json:"title"`
	Name          string `json:"name"`
	Price         any    `json:"price"`
	OperationType any    `json:"operation_type"`
}

// pepperPayload suporta Payload v1.0 (plano) e Payload v2.0 (modular com transaction objeto e tracking).
type pepperPayload struct {
	Event         string            `json:"event"`
	Hash          string            `json:"hash"`
	Transaction   pepperTransaction `json:"transaction"`
	PaymentStatus string            `json:"payment_status"`
	Status        string            `json:"status"`
	PaymentMethod string            `json:"payment_method"`
	Currency      string            `json:"currency"`
	Token         string            `json:"token"`
	Secret        string            `json:"secret"`
	Amount        any               `json:"amount"`
	AmountLiquid  any               `json:"amount_liquid"`
	UTMSource     string            `json:"utm_source"`
	UTMCampaign   string            `json:"utm_campaign"`
	UTMContent    string            `json:"utm_content"`
	UTMTerm       string            `json:"utm_term"`
	UTMMedium     string            `json:"utm_medium"`
	SRC           string            `json:"src"`
	SCK           string            `json:"sck"`
	Tracking      map[string]any    `json:"tracking"`
	Customer      struct {
		Name        string `json:"name"`
		Email       string `json:"email"`
		PhoneNumber string `json:"phone_number"`
		Phone       string `json:"phone"`
	} `json:"customer"`
	Offer struct {
		Hash  string `json:"hash"`
		Title string `json:"title"`
		Price any    `json:"price"`
	} `json:"offer"`
	Product struct {
		Hash  string `json:"hash"`
		ID    any    `json:"id"`
		Title string `json:"title"`
		Name  string `json:"name"`
	} `json:"product"`
	Items []pepperItem `json:"items"`
	Cart  []pepperItem `json:"cart"`
}

// Pepper processa o webhook /webhooks/pepper.
func (h *Webhooks) Pepper(w http.ResponseWriter, r *http.Request) {
	rawBody, _ := readWebhookBody(r)
	var p pepperPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	st := util.FirstNonEmpty(p.PaymentStatus, p.Status, p.Transaction.PaymentStatus, p.Transaction.Status)
	eventName := resolvePepperEventName(p.Event, st)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(st, p.Event),
		})
		return
	}

	accID := ExtractAccountID(r)
	hmacHeader := util.FirstNonEmpty(r.Header.Get("X-Pepper-Signature"), r.Header.Get("X-Signature"), r.Header.Get("Signature"))
	if !h.validateHMACOrToken(r.Context(), r, accID, "pepper", rawBody, hmacHeader, "", p.Token, p.Secret) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildPepperPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolvePepperEventName(rawEvent, rawStatus string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(rawStatus))

	// Evita falso reembolso quando é apenas solicitação pendente
	if st == "refundrequested" || st == "refund_requested" || ev == "refund_requested" ||
		st == "processing" || st == "refused" || st == "canceled" || st == "cancelled" {
		return ""
	}
	if st == "paid" || st == "approved" || st == "pago" || ev == "purchase_approved" || ev == "transaction.paid" {
		return domain.EventPurchase
	}
	if st == "waiting_payment" || st == "pending" {
		return domain.EventAddPaymentInfo
	}
	return detectRefundOrChargeback(ev, st)
}

func buildPepperPurchaseInput(p pepperPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Customer.Name)
	phone := util.FirstNonEmpty(p.Customer.PhoneNumber, p.Customer.Phone)

	items := p.Items
	if len(items) == 0 {
		items = p.Cart
	}
	var itemPrice any
	ids, names := make([]string, 0, len(items)), make([]string, 0, len(items))
	for _, it := range items {
		if id := util.FirstNonEmpty(it.Hash, anyString(it.ProductID), anyString(it.ID)); id != "" {
			ids = append(ids, id)
		}
		if nm := util.FirstNonEmpty(strings.TrimSpace(it.Title), strings.TrimSpace(it.Name)); nm != "" {
			names = append(names, nm)
		}
		if itemPrice == nil {
			itemPrice = it.Price
		}
	}

	value := util.ParseMoneyCents(p.Amount)
	for _, cand := range []any{p.Transaction.Amount, p.Offer.Price, itemPrice, p.AmountLiquid, p.Transaction.AmountLiquid} {
		if value == 0 {
			value = util.ParseMoneyCents(cand)
		}
	}

	tr := p.Tracking
	utmSrc := util.FirstNonEmpty(anyString(tr["utm_source"]), anyString(tr["src"]), p.UTMSource, p.SRC)
	utmMed := util.FirstNonEmpty(anyString(tr["utm_medium"]), p.UTMMedium)
	utmCamp := util.FirstNonEmpty(anyString(tr["utm_campaign"]), p.UTMCampaign)
	utmCont := util.FirstNonEmpty(anyString(tr["utm_content"]), p.UTMContent)
	utmTerm := util.FirstNonEmpty(anyString(tr["utm_term"]), p.UTMTerm)

	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(tr),
		util.ExtractUserIDFromAny(utmSrc, utmTerm, utmCont, utmMed, utmCamp, p.SCK),
		util.ExtractUserIDDeep(raw),
	)

	return purchaseInput{
		GatewayName:       "pepper",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(p.Transaction.Hash, p.Transaction.ID, p.Hash),
		Value:             value,
		Currency:          util.FirstNonEmpty(strings.TrimSpace(p.Currency), "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             p.Customer.Email,
		Phone:             phone,
		ProductID:         util.FirstNonEmpty(p.Product.Hash, anyString(p.Product.ID), p.Offer.Hash, strings.Join(ids, ",")),
		ProductName:       util.FirstNonEmpty(p.Product.Title, p.Product.Name, p.Offer.Title, strings.Join(names, ",")),
		UTMSource:         strings.TrimSpace(utmSrc),
		UTMMedium:         strings.TrimSpace(utmMed),
		UTMCampaign:       strings.TrimSpace(utmCamp),
		UTMContent:        strings.TrimSpace(utmCont),
		UTMTerm:           strings.TrimSpace(utmTerm),
		GCLID:             anyString(tr["gclid"]),
		TTClid:            anyString(tr["ttclid"]),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
}
