package whatsappai

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

func (a *Analyzer) analyzeSingleChat(
	ctx context.Context,
	apiKey, model, sysPrompt string,
	qualStage, saleStage *domain.CRMStage,
	qualStageID, saleStageID int64,
	cand repo.AIChatCandidate,
	force bool,
) chatAnalysisOutcome {
	minMsgID := int64(0)
	if cand.AIQualified {
		minMsgID = cand.AIQualifiedMsgID
		if minMsgID == 0 {
			minMsgID = cand.AILastAnalyzedMsgID
		}
	}
	msgs, err := a.AI.ListChatMessagesForAI(ctx, cand.ChatID, minMsgID, cand.AILastAnalyzedMsgID, aiContextBeforeCursor, aiMaxMessagesPerChat)
	if err != nil || len(msgs) == 0 {
		return chatAnalysisOutcome{}
	}

	pf := evaluateChatPrefilter(cand, msgs, force)
	if !pf.ShouldAnalyze {
		if pf.AdvanceCursor {
			_ = a.AI.UpdateChatAICursor(ctx, cand.ChatID, cand.NewestMsgID, false, 0, "")
		}
		return chatAnalysisOutcome{Skipped: true}
	}

	msgByID := make(map[int64]*domain.WhatsAppMessage, len(msgs))
	for _, m := range msgs {
		msgByID[m.ID] = m
	}
	u, _ := a.Users.FindByID(ctx, cand.TrackedUserID)
	if u == nil {
		return chatAnalysisOutcome{}
	}
	pixel, _ := a.Pixels.FindByID(ctx, cand.PixelID)

	priorSales := a.AI.ListPriorPurchasesSummary(ctx, cand.AccountID, cand.ChatID, cand.TrackedUserID)
	ctxHeader := BuildChatContextHeader(cand.AIQualified, cand.AIQualifiedSummary, priorSales, cand.AILastAnalyzedMsgID)
	built := buildMultimodalUserParts(ctx, apiKey, a.Storage, a.WhatsApp, msgs, cand.AILastAnalyzedMsgID, cand.AIQualified, ctxHeader)

	res, usage, err := callOpenAIAnalysis(ctx, apiKey, model, sysPrompt, built.Parts)
	if err != nil && built.HasPDF {
		var httpErr *openAIHTTPError
		if errors.As(err, &httpErr) && httpErr.isBadRequest() {
			slog.Warn("whatsapp ai pdf attachment rejected by openai, retrying without pdf", "account_id", cand.AccountID, "chat_id", cand.ChatID)
			res, usage, err = callOpenAIAnalysis(ctx, apiKey, model, sysPrompt, built.NoPDFParts)
		}
	}
	if err != nil {
		slog.Warn("whatsapp ai analysis failed", "account_id", cand.AccountID, "chat_id", cand.ChatID, "error", err)
		return chatAnalysisOutcome{Err: err}
	}

	a.persistAnalyzedMediaSummaries(ctx, msgByID, built.AttachedMediaIDs, res.MediaSummaries)

	out := chatAnalysisOutcome{Analyzed: true, Usage: usage}
	markQualified := cand.AIQualified
	var qualMsgID int64
	var qualSummary string
	if !cand.AIQualified && res.Qualified.IsQualified && res.Qualified.Confidence == "high" {
		applied := a.applyQualification(ctx, pixel, u, cand, qualStage, qualStageID, saleStageID, res.Qualified, msgByID)
		if applied || a.AI.HasActiveChatAIQualification(ctx, cand.ChatID) {
			if applied {
				out.Qualifications++
			}
			markQualified = true
			qualMsgID = resolveValidMsgID(res.Qualified.TriggerMessageID, cand.NewestMsgID, msgByID)
			qualSummary = strings.TrimSpace(res.Qualified.Reason)
		}
	}

	for _, sale := range res.NewSales {
		if sale.Confidence != "certain" {
			continue
		}
		if a.applySale(ctx, pixel, u, cand, saleStage, saleStageID, sale, msgByID) {
			out.Sales++
			markQualified = true
			if qualMsgID == 0 {
				qualMsgID = resolveValidMsgID(sale.EvidenceMessageID, cand.NewestMsgID, msgByID)
				qualSummary = strings.TrimSpace(sale.Reason)
			}
		}
	}

	effectiveCursor := cand.NewestMsgID
	if built.RetryCursorCap > 0 && built.RetryCursorCap < effectiveCursor {
		effectiveCursor = built.RetryCursorCap
	}
	_ = a.AI.UpdateChatAICursor(ctx, cand.ChatID, effectiveCursor, markQualified, qualMsgID, qualSummary)
	return out
}

func (a *Analyzer) persistAnalyzedMediaSummaries(
	ctx context.Context,
	msgByID map[int64]*domain.WhatsAppMessage,
	attachedIDs []int64,
	summaries []MediaSummary,
) {
	saved := make(map[int64]bool, len(summaries))
	for _, ms := range summaries {
		if m, ok := msgByID[ms.MessageID]; ok && m.MessageType != "audio" && strings.TrimSpace(ms.Summary) != "" {
			_ = a.WhatsApp.SaveMessageAITranscript(ctx, ms.MessageID, strings.TrimSpace(ms.Summary))
			saved[ms.MessageID] = true
		}
	}
	for _, id := range attachedIDs {
		if saved[id] {
			continue
		}
		if m, ok := msgByID[id]; ok && m.MessageType != "audio" && strings.TrimSpace(m.AITranscript) == "" {
			_ = a.WhatsApp.SaveMessageAITranscript(ctx, id, analyzedMediaMarkerText)
		}
	}
}
