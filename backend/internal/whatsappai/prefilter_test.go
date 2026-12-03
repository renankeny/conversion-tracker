package whatsappai

import (
	"testing"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

func TestShouldDeferForDebounce(t *testing.T) {
	now := time.Now()
	activeChat := repo.AIChatCandidate{
		LastMessageTime: now.Add(-4 * time.Minute),
		NewMsgCount:     2,
	}
	if !shouldDeferForDebounce(activeChat, 15, now, false) {
		t.Fatal("expected active chat within 15m debounce window to defer")
	}
	if shouldDeferForDebounce(activeChat, 15, now, true) {
		t.Fatal("expected manual force to bypass debounce")
	}
	if shouldDeferForDebounce(activeChat, 0, now, false) {
		t.Fatal("expected debounce=0 never to defer")
	}

	quietChat := repo.AIChatCandidate{LastMessageTime: now.Add(-20 * time.Minute), NewMsgCount: 2}
	if shouldDeferForDebounce(quietChat, 15, now, false) {
		t.Fatal("expected quiet chat past debounce window to proceed")
	}

	receiptChat := activeChat
	receiptChat.HasNewReceiptMedia = true
	if shouldDeferForDebounce(receiptChat, 15, now, false) {
		t.Fatal("expected new receipt image/PDF to bypass debounce")
	}

	burstChat := activeChat
	burstChat.NewMsgCount = 10
	if shouldDeferForDebounce(burstChat, 15, now, false) {
		t.Fatal("expected large burst of new messages to bypass debounce")
	}
}

func TestEvaluateChatPrefilter_UnqualifiedCases(t *testing.T) {
	noNew := evaluateChatPrefilter(
		repo.AIChatCandidate{AILastAnalyzedMsgID: 10},
		[]*domain.WhatsAppMessage{{ID: 10, Content: "Olá, quero saber mais"}},
		false,
	)
	if noNew.ShouldAnalyze || noNew.AdvanceCursor {
		t.Fatalf("expected no_new_messages skip without cursor advance, got %+v", noNew)
	}

	trivial := evaluateChatPrefilter(
		repo.AIChatCandidate{AILastAnalyzedMsgID: 10},
		[]*domain.WhatsAppMessage{
			{ID: 10, Content: "Oi"},
			{ID: 11, Content: "Ok 👍"},
			{ID: 12, MessageType: "sticker"},
		},
		false,
	)
	if trivial.ShouldAnalyze || !trivial.AdvanceCursor {
		t.Fatalf("expected trivial_only skip with cursor advance, got %+v", trivial)
	}

	singleGreeting := evaluateChatPrefilter(
		repo.AIChatCandidate{AILastAnalyzedMsgID: 0, TotalInboundCount: 1},
		[]*domain.WhatsAppMessage{{ID: 1, IsFromMe: false, Content: "Olá, vim pelo anúncio e tenho interesse"}},
		false,
	)
	if singleGreeting.ShouldAnalyze || !singleGreeting.AdvanceCursor {
		t.Fatalf("expected single short greeting to skip OpenAI, got %+v", singleGreeting)
	}

	outboundOnly := evaluateChatPrefilter(
		repo.AIChatCandidate{AILastAnalyzedMsgID: 1, TotalInboundCount: 1},
		[]*domain.WhatsAppMessage{
			{ID: 1, IsFromMe: false, Content: "Oi"},
			{ID: 2, IsFromMe: true, Content: "Olá! Tudo bem? Posso te ajudar com nossos planos?"},
		},
		false,
	)
	if outboundOnly.ShouldAnalyze || !outboundOnly.AdvanceCursor {
		t.Fatalf("expected outbound_only follow-up to skip OpenAI, got %+v", outboundOnly)
	}

	activeLead := evaluateChatPrefilter(
		repo.AIChatCandidate{AILastAnalyzedMsgID: 2, TotalInboundCount: 2},
		[]*domain.WhatsAppMessage{
			{ID: 1, IsFromMe: false, Content: "Oi"},
			{ID: 2, IsFromMe: true, Content: "Olá! Como posso ajudar?"},
			{ID: 3, IsFromMe: false, Content: "Quero saber como funciona a mentoria e se tem vagas para este mês"},
		},
		false,
	)
	if !activeLead.ShouldAnalyze {
		t.Fatalf("expected active unqualified lead to trigger OpenAI, got %+v", activeLead)
	}
}

func TestEvaluateChatPrefilter_QualifiedAndRecentSaleCases(t *testing.T) {
	qualBanter := evaluateChatPrefilter(
		repo.AIChatCandidate{AIQualified: true, AILastAnalyzedMsgID: 20},
		[]*domain.WhatsAppMessage{
			{ID: 21, IsFromMe: false, Content: "Vou conversar com meu sócio amanhã e te aviso"},
		},
		false,
	)
	if qualBanter.ShouldAnalyze || !qualBanter.AdvanceCursor {
		t.Fatalf("expected qualified chat without sale signal to skip OpenAI, got %+v", qualBanter)
	}

	qualOutboundBanner := evaluateChatPrefilter(
		repo.AIChatCandidate{AIQualified: true, AILastAnalyzedMsgID: 20},
		[]*domain.WhatsAppMessage{
			{ID: 21, IsFromMe: true, MessageType: "image", MediaStatus: domain.MediaStatusReady, Content: "Olha nosso catálogo novo"},
		},
		false,
	)
	if qualOutboundBanner.ShouldAnalyze {
		t.Fatalf("expected outbound promo image after qualification to skip OpenAI, got %+v", qualOutboundBanner)
	}

	qualPixText := evaluateChatPrefilter(
		repo.AIChatCandidate{AIQualified: true, AILastAnalyzedMsgID: 20},
		[]*domain.WhatsAppMessage{
			{ID: 21, IsFromMe: false, Content: "Acabei de fazer o pix de R$ 297,00"},
		},
		false,
	)
	if !qualPixText.ShouldAnalyze {
		t.Fatalf("expected qualified chat with PIX mention to trigger OpenAI, got %+v", qualPixText)
	}

	qualLeadImage := evaluateChatPrefilter(
		repo.AIChatCandidate{AIQualified: true, AILastAnalyzedMsgID: 20},
		[]*domain.WhatsAppMessage{
			{ID: 21, IsFromMe: false, MessageType: "image", MediaStatus: domain.MediaStatusReady},
		},
		false,
	)
	if !qualLeadImage.ShouldAnalyze {
		t.Fatalf("expected lead image after qualification to always trigger OpenAI, got %+v", qualLeadImage)
	}

	recentSaleThanks := evaluateChatPrefilter(
		repo.AIChatCandidate{AIQualified: true, HasRecentSale: true, AILastAnalyzedMsgID: 30},
		[]*domain.WhatsAppMessage{
			{ID: 31, IsFromMe: false, Content: "Muito obrigado pelo atendimento, recebi o acesso certinho!"},
		},
		false,
	)
	if recentSaleThanks.ShouldAnalyze || !recentSaleThanks.AdvanceCursor {
		t.Fatalf("expected post-sale thank-you chatter to skip OpenAI, got %+v", recentSaleThanks)
	}

	recentSaleRebuy := evaluateChatPrefilter(
		repo.AIChatCandidate{AIQualified: true, HasRecentSale: true, AILastAnalyzedMsgID: 30},
		[]*domain.WhatsAppMessage{
			{ID: 31, IsFromMe: false, Content: "Quero comprar mais uma unidade, mandei outro pix"},
		},
		false,
	)
	if !recentSaleRebuy.ShouldAnalyze {
		t.Fatalf("expected explicit rebuy after recent sale to trigger OpenAI, got %+v", recentSaleRebuy)
	}
}
