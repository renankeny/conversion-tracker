package whatsappai

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

const (
	debounceBypassMinNewMsgs = 8
	shortGreetingMaxRunes    = 90
)

type prefilterDecision struct {
	ShouldAnalyze bool
	AdvanceCursor bool
	Reason        string
}

var monetaryRegex = regexp.MustCompile(`(?i)(r\$\s*\d|\b\d{2,5}[,.]\d{2}\b|\b\d{3,5}\s*(reais|real|conto)\b)`)

var trivialMessages = map[string]struct{}{
	"ok": {}, "okay": {}, "oki": {}, "blz": {}, "beleza": {}, "obrigado": {}, "obrigada": {},
	"obg": {}, "vlw": {}, "valeu": {}, "sim": {}, "nao": {}, "s": {}, "n": {}, "oi": {},
	"ola": {}, "bom dia": {}, "boa tarde": {}, "boa noite": {}, "tudo bem": {}, "td bem": {},
	"joia": {}, "certo": {}, "entendi": {}, "legal": {}, "show": {}, "top": {}, "perfeito": {},
	"amem": {}, "de nada": {}, "disponha": {}, "haha": {}, "hahaha": {}, "kkk": {}, "kkkk": {},
	"kkkkk": {}, "rs": {}, "rsrs": {}, "ta": {}, "ta bom": {}, "tudo certo": {}, "combinado": {},
	"maravilha": {}, "otimo": {}, "fechou": {},
}

var saleKeywords = []string{
	"pix", "pago", "paguei", "pagar", "pagamento", "comprovante", "transferi", "transferencia",
	"ted", "boleto", "cartao", "credito", "debito", "parcela", "parcelado", "fechado", "fechei",
	"comprei", "compra", "pedido", "nota fiscal", "recibo", "fatura", "confirmado", "confirmada",
	"aprovado", "aprovada", "liberado", "liberada", "acesso liberado", "contrato", "assinado",
	"assinei", "enviei", "mandei", "efetuei", "realizei", "finalizei", "conclui", "valor",
	"reais", "matricula", "inscricao", "investimento", "link de pagamento", "checkout",
}

var rebuyKeywords = []string{
	"pix", "paguei", "comprovante", "novo pedido", "outra compra", "mais um", "mais uma",
	"segunda compra", "renovar", "renovacao", "recompra", "comprei de novo", "comprei outro",
	"fazer outro", "fechar mais",
}

// shouldDeferForDebounce evita auditar conversas que ainda estão em andamento ativo,
// aguardando o tempo de silêncio global (exceto se chegou imagem/PDF ou lote grande).
func shouldDeferForDebounce(cand repo.AIChatCandidate, debounceMin int, now time.Time, force bool) bool {
	if force || debounceMin <= 0 || cand.LastMessageTime.IsZero() {
		return false
	}
	if cand.HasNewReceiptMedia || cand.NewMsgCount >= debounceBypassMinNewMsgs {
		return false
	}
	return now.Sub(cand.LastMessageTime) < time.Duration(debounceMin)*time.Minute
}

func evaluateChatPrefilter(cand repo.AIChatCandidate, msgs []*domain.WhatsAppMessage, force bool) prefilterDecision {
	var (
		newCount              int
		totalInbound          int
		newInbound            int
		maxNewInboundRunes    int
		hasNewAudio           bool
		hasNewImage           bool
		hasNewPDF             bool
		hasNewSubstantiveText bool
		hasSaleSignal         bool
		hasRebuySignal        bool
	)

	for _, m := range msgs {
		if !m.IsFromMe {
			totalInbound++
		}
		if m.ID <= cand.AILastAnalyzedMsgID {
			continue
		}
		newCount++
		if !m.IsFromMe {
			newInbound++
		}
		text := strings.TrimSpace(m.Content)
		if !m.IsFromMe {
			if n := len([]rune(text)); n > maxNewInboundRunes {
				maxNewInboundRunes = n
			}
		}
		if m.MessageType == "audio" && m.MediaStatus == domain.MediaStatusReady {
			hasNewAudio = true
		}
		if m.MessageType == "image" && m.MediaStatus == domain.MediaStatusReady {
			if !cand.AIQualified || !m.IsFromMe || containsSaleSignal(text) {
				hasNewImage = true
			}
		}
		if m.MessageType == "document" && isPDFMessage(m) && m.MediaStatus == domain.MediaStatusReady {
			hasNewPDF = true
		}
		if text != "" && !isTrivialMessage(text) {
			hasNewSubstantiveText = true
		}
		if containsSaleSignal(text) {
			hasSaleSignal = true
		}
		if containsRebuySignal(text) {
			hasRebuySignal = true
		}
	}

	if totalInbound < cand.TotalInboundCount {
		totalInbound = cand.TotalInboundCount
	}
	if newCount == 0 {
		return prefilterDecision{ShouldAnalyze: false, AdvanceCursor: false, Reason: "no_new_messages"}
	}
	hasNewMedia := hasNewAudio || hasNewImage || hasNewPDF
	if !hasNewMedia && !hasNewSubstantiveText {
		return prefilterDecision{ShouldAnalyze: false, AdvanceCursor: true, Reason: "trivial_only"}
	}
	if force {
		return prefilterDecision{ShouldAnalyze: true, Reason: "manual_force"}
	}
	if cand.HasRecentSale {
		if hasNewImage || hasNewPDF || hasNewAudio || hasRebuySignal {
			return prefilterDecision{ShouldAnalyze: true, Reason: "recent_sale_rebuy_signal"}
		}
		return prefilterDecision{ShouldAnalyze: false, AdvanceCursor: true, Reason: "recent_sale_post_chatter"}
	}
	if cand.AIQualified {
		if hasNewMedia || hasSaleSignal {
			return prefilterDecision{ShouldAnalyze: true, Reason: "qualified_sale_signal"}
		}
		return prefilterDecision{ShouldAnalyze: false, AdvanceCursor: true, Reason: "qualified_no_sale_signal"}
	}
	if newInbound == 0 && !hasNewImage && !hasNewPDF && !hasSaleSignal {
		return prefilterDecision{ShouldAnalyze: false, AdvanceCursor: true, Reason: "outbound_only"}
	}
	if totalInbound <= 1 && !hasNewMedia && !hasSaleSignal && maxNewInboundRunes <= shortGreetingMaxRunes {
		return prefilterDecision{ShouldAnalyze: false, AdvanceCursor: true, Reason: "single_short_greeting"}
	}
	return prefilterDecision{ShouldAnalyze: true, Reason: "unqualified_active_lead"}
}

func isTrivialMessage(raw string) bool {
	norm := normalizeForFilter(raw)
	if norm == "" {
		return true
	}
	if _, ok := trivialMessages[norm]; ok {
		return true
	}
	return len([]rune(norm)) <= 2
}

func containsSaleSignal(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	if monetaryRegex.MatchString(raw) {
		return true
	}
	norm := normalizeForFilter(raw)
	for _, kw := range saleKeywords {
		if strings.Contains(norm, kw) {
			return true
		}
	}
	return false
}

func containsRebuySignal(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	if monetaryRegex.MatchString(raw) {
		return true
	}
	norm := normalizeForFilter(raw)
	for _, kw := range rebuyKeywords {
		if strings.Contains(norm, kw) {
			return true
		}
	}
	return false
}

func normalizeForFilter(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		r = foldPortugueseRune(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func foldPortugueseRune(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ã', 'ä':
		return 'a'
	case 'é', 'è', 'ê', 'ë':
		return 'e'
	case 'í', 'ì', 'î', 'ï':
		return 'i'
	case 'ó', 'ò', 'ô', 'õ', 'ö':
		return 'o'
	case 'ú', 'ù', 'û', 'ü':
		return 'u'
	case 'ç':
		return 'c'
	}
	return r
}
