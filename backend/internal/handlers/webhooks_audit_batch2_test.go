package handlers

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

func TestGreennLastlinkPepper_CriticalFixes(t *testing.T) {
	// Greenn: contractUpdated (currentSale) + array saleMetas
	greennBody := `{"type":"contract","event":"contractUpdated","currentStatus":"paid","currentSale":{"id":777,"total":197.50},"client":{"name":"Lia","email":"lia@g.com","cellphone":"11999990000","city":"Recife","uf":"PE"},"saleMetas":[{"meta_key":"utm_source","meta_value":"fb|userIdGRN123|"},{"meta_key":"utm_campaign","meta_value":"recorrencia"}]}`
	var gp greennPayload
	gRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(greennBody)), &gp)
	if err != nil {
		t.Fatal(err)
	}
	sale := resolveGreennSale(gp)
	gin := buildGreennPurchaseInput(gp, sale, resolveGreennEventName(gp.Event, gp.CurrentStatus), 1, "", gRaw)
	if gin.OrderID != "777" || gin.Value != 197.5 || gin.ExternalID != "GRN123" || gin.UTMCampaign != "recorrencia" || gin.State != "PE" {
		t.Fatalf("greenn mismatch: %+v", gin)
	}
	if resolveGreennEventName("saleUpdated", "waiting_payment") != domain.EventAddPaymentInfo {
		t.Fatal("greenn waiting_payment deveria ser AddPaymentInfo")
	}

	// Lastlink: Recurrent_Payment + Purchase_Request_Confirmed + Price objeto {Value}
	if resolveLastlinkEventName("Recurrent_Payment", "") != domain.EventPurchase || resolveLastlinkEventName("Purchase_Request_Confirmed", "") != domain.EventAddPaymentInfo {
		t.Fatal("lastlink events mismatch")
	}
	llBody := `{"Event":"Recurrent_Payment","Data":{"Buyer":{"Name":"Leo","Email":"l@l.com"},"Purchase":{"PaymentId":"LL9","Price":{"Value":149.90}},"Utm":{"UtmSource":"ig|userIdLLK999|"}}}`
	var lp lastlinkPayload
	lRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(llBody)), &lp)
	if err != nil {
		t.Fatal(err)
	}
	lin := buildLastlinkPurchaseInput(lp, domain.EventPurchase, 1, "", lRaw)
	if lin.Value != 149.9 || lin.ExternalID != "LLK999" || lin.OrderID != "LL9" {
		t.Fatalf("lastlink mismatch: %+v", lin)
	}

	// Pepper v2: transaction objeto + tracking aninhado + refundRequested ignorado + waiting_payment
	if resolvePepperEventName("transaction", "refundRequested") != "" || resolvePepperEventName("transaction", "waiting_payment") != domain.EventAddPaymentInfo {
		t.Fatal("pepper event mapping failed")
	}
	pepBody := `{"event":"transaction","transaction":{"hash":"PEP8","payment_status":"paid","amount":9700},"customer":{"name":"Caio","email":"c@p.com"},"tracking":{"utm_source":"meta|userIdPEP777|","utm_campaign":"c_pep"}}`
	var pp pepperPayload
	pRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(pepBody)), &pp)
	if err != nil {
		t.Fatalf("pepper v2 object transaction decode failed: %v", err)
	}
	pin := buildPepperPurchaseInput(pp, resolvePepperEventName(pp.Event, pp.Transaction.PaymentStatus), 1, "", pRaw)
	if pin.OrderID != "PEP8" || pin.Value != 97 || pin.ExternalID != "PEP777" || pin.UTMCampaign != "c_pep" {
		t.Fatalf("pepper v2 mismatch: %+v", pin)
	}
}

func TestAppmaxVegaPagTrustDoppusOnixPay_CriticalFixes(t *testing.T) {
	// Appmax: Signature HMAC-SHA256 + chargeback_vencido ignorado + OrderPaidByPix + total_amount centavos
	if resolveAppmaxEventName("", "chargeback_vencido") != "" {
		t.Fatal("appmax chargeback_vencido nao pode gerar Chargeback")
	}
	if resolveAppmaxEventName("OrderPaidByPix", "") != domain.EventPurchase || resolveAppmaxEventName("OrderPixCreated", "") != domain.EventAddPaymentInfo {
		t.Fatal("appmax pix events mismatch")
	}
	appBody := `{"event":"OrderUpsell","data":{"id":321,"total_amount":15000,"customer":{"firstname":"Eva","lastname":"Luz","email":"e@a.com","phone_number":"11988887777"}}}`
	secret := "appmax_sec"
	sig := util.GenerateHMACSHA256([]byte(appBody), secret)
	if !matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: []byte(appBody), hmacSHA256: sig}) {
		t.Fatal("appmax Signature HMAC-SHA256 deveria validar")
	}
	var ap appmaxPayload
	aRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(appBody)), &ap)
	if err != nil {
		t.Fatal(err)
	}
	ain := buildAppmaxPurchaseInput(ap.Data, ap.Event, domain.EventPurchase, 1, "", aRaw)
	if ain.Value != 150 || !ain.IsUpsell || ain.Phone != "11988887777" {
		t.Fatalf("appmax mismatch: %+v", ain)
	}

	// Vega: centavos (10000 -> 100), charge_back -> Chargeback, transaction_token
	if resolveVegaEventName("", "charge_back") != domain.EventChargeback || resolveVegaEventName("", "pending") != domain.EventAddPaymentInfo {
		t.Fatal("vega status mapping failed")
	}
	vegaBody := `{"transaction_token":"VCP999","status":"approved","total_price":10000,"customer":{"name":"Ivo","email":"i@v.com"}}`
	var vp vegaPayload
	vRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(vegaBody)), &vp)
	if err != nil {
		t.Fatal(err)
	}
	vin := buildVegaPurchaseInput(vp, domain.EventPurchase, 1, "", vRaw)
	if vin.Value != 100 || vin.OrderID != "VCP999" {
		t.Fatalf("vega v2 cents/token mismatch: %+v", vin)
	}

	// PagTrust: prioriza full_price (7.00) sobre price líquido (6.65) + PURCHASE_BILLET_PRINTED + PURCHASE_PROTEST
	if resolvePagTrustEventName("PURCHASE_BILLET_PRINTED") != domain.EventAddPaymentInfo || resolvePagTrustEventName("PURCHASE_PROTEST") != domain.EventChargeback {
		t.Fatal("pagtrust event mapping failed")
	}
	ptBody := `{"event":"PURCHASE_APPROVED","creation_date":1718025600000,"data":{"buyer":{"name":"Sol","email":"s@p.com"},"purchase":{"transaction":"PT1","price":{"value":"6.65","currency_value":"BRL"},"full_price":{"value":"7.00","currency_value":"BRL"},"order_bump":{"is_order_bump":true}}}}`
	var ptp pagtrustPayload
	ptRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(ptBody)), &ptp)
	if err != nil {
		t.Fatal(err)
	}
	ptin := buildPagTrustPurchaseInput(ptp, domain.EventPurchase, 1, "", ptRaw)
	if ptin.Value != 7 || !ptin.IsOrderBump {
		t.Fatalf("pagtrust full_price/order_bump mismatch: %+v", ptin)
	}

	// Doppus: COMPLETED, WAITING, REVERSED, CONTESTED + items[].description
	if resolveDoppusEventName("", "WAITING", "", 0) != domain.EventAddPaymentInfo ||
		resolveDoppusEventName("", "REVERSED", "", 0) != domain.EventRefund ||
		resolveDoppusEventName("", "CONTESTED", "", 0) != domain.EventChargeback ||
		resolveDoppusEventName("", "COMPLETED", "", 0) != domain.EventPurchase {
		t.Fatal("doppus status mapping failed")
	}

	// Onix Pay: address=[] tolerado + originalAmount/originalCurrency coerentes
	onixBody := `{"event":"TRANSACTION_PAID","orderId":4455,"client":{"name":"Teo","email":"t@o.com","address":[]},"transaction":{"id":9988,"amount":0,"currency":"BRL","originalAmount":20,"originalCurrency":"USD"}}`
	var op onixPayPayload
	oRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(onixBody)), &op)
	if err != nil {
		t.Fatalf("onix address=[] decode failed: %v", err)
	}
	oin := buildOnixPayPurchaseInput(op, domain.EventPurchase, 1, "", oRaw)
	if oin.Value != 20 || oin.Currency != "USD" || oin.OrderID != "4455" {
		t.Fatalf("onix currency/value mismatch: %+v", oin)
	}
}
