package handlers

// apiEventRequest representa o payload de um evento enviado via API externa.
// Usa snake_case para consistência com a convenção REST da API pública.
type apiEventRequest struct {
	// Obrigatórios
	PixelName  string `json:"pixel_name"`  // Nome do pixel cadastrado
	EventName  string `json:"event_name"`  // PageView, Purchase, Lead, AddToCart, etc
	ExternalID string `json:"external_id"` // ID único do usuário (obrigatório)

	// Identificadores opcionais
	EventID   string `json:"event_id,omitempty"`   // ID do evento (gerado se omitido)
	IDWpp     string `json:"id_wpp,omitempty"`     // ID WhatsApp (se aplicável)
	EventTime *int64 `json:"event_time,omitempty"` // Unix timestamp (padrão: now)

	// Dados do produto/conversão
	ContentID   string   `json:"content_id,omitempty"`   // ID do produto
	ContentName string   `json:"content_name,omitempty"` // Nome do produto
	ContentType string   `json:"content_type,omitempty"` // "product" ou "product_group"
	Value       *float64 `json:"value,omitempty"`        // Valor monetário
	Currency    string   `json:"currency,omitempty"`     // BRL, USD, etc
	OrderID     string   `json:"order_id,omitempty"`     // ID do pedido (recomendado Purchase)
	NumItems    *int     `json:"num_items,omitempty"`    // Quantidade de itens

	// Dados do usuário (PII)
	Email     string `json:"email,omitempty"`
	Phone     string `json:"phone,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	LastName  string `json:"last_name,omitempty"`

	// Localização (inferida do IP se omitida)
	Country    string `json:"country,omitempty"`
	State      string `json:"state,omitempty"`
	City       string `json:"city,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
	ClientIP   string `json:"client_ip,omitempty"` // IP do usuário final (padrão: request IP)

	// Identificadores de rastreamento
	FBP          string `json:"fbp,omitempty"`            // Cookie _fbp do Meta Pixel
	FBC          string `json:"fbc,omitempty"`            // Cookie _fbc do Meta Pixel
	TTClid       string `json:"ttclid,omitempty"`         // TikTok Click ID
	TTP          string `json:"ttp,omitempty"`            // Cookie _ttp do TikTok
	GCLID        string `json:"gclid,omitempty"`          // Google Click ID
	WBraid       string `json:"wbraid,omitempty"`         // Google Wbraid
	GBraid       string `json:"gbraid,omitempty"`         // Google Gbraid
	GA4ClientID  string `json:"ga4_client_id,omitempty"`  // Cookie _ga Client ID
	GA4SessionID string `json:"ga4_session_id,omitempty"` // Cookie _ga_<id> Session ID

	// URLs e contexto
	SourceURL        string `json:"source_url,omitempty"` // URL da página de origem
	Referrer         string `json:"referrer,omitempty"`   // Referrer HTTP
	ActionSource     string `json:"action_source,omitempty"`
	MessagingChannel string `json:"messaging_channel,omitempty"`
	CtwaClid         string `json:"ctwa_clid,omitempty"`
	PageID           string `json:"page_id,omitempty"`

	// User Agent (inferido do request se omitido)
	ClientUserAgent string `json:"client_user_agent,omitempty"`

	// UTMs (primeira origem)
	UTMSource   string `json:"utm_source,omitempty"`
	UTMCampaign string `json:"utm_campaign,omitempty"`
	UTMMedium   string `json:"utm_medium,omitempty"`
	UTMContent  string `json:"utm_content,omitempty"`
	UTMTerm     string `json:"utm_term,omitempty"`
}

// apiBatchRequest permite enviar múltiplos eventos em uma única requisição.
type apiBatchRequest struct {
	Events []apiEventRequest `json:"events"`
}
