package whatsappai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/notify"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
	"github.com/renankeny/conversion-tracker/backend/internal/storage"
)

const (
	aiChatWorkerConcurrency = 4
	aiMaxMessagesPerChat    = 25
	aiContextBeforeCursor   = 4
)

type Analyzer struct {
	AI       *repo.WhatsAppAIRepo
	WhatsApp *repo.WhatsAppRepo
	Pixels   *repo.PixelRepo
	Users    *repo.UserRepo
	CRM      *repo.CRMRepo
	MetaAcc  *repo.MetaAccountRepo
	Storage  *storage.MediaStorage
	Enqueuer EventEnqueuer
	Notify   *notify.Service
	Redis    *redis.Client
}

type RunSummary struct {
	AnalyzedChats    int    `json:"analyzed_chats"`
	Qualifications   int    `json:"qualifications"`
	Sales            int    `json:"sales"`
	SkippedPrefilter int    `json:"skipped_prefilter"`
	SkippedDebounce  int    `json:"skipped_debounce"`
	SkippedMedia     int    `json:"skipped_media"`
	PromptTokens     int    `json:"prompt_tokens"`
	CachedTokens     int    `json:"cached_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	Errors           int    `json:"errors"`
	LastError        string `json:"last_error,omitempty"`
}

type chatAnalysisOutcome struct {
	Qualifications int
	Sales          int
	Analyzed       bool
	Skipped        bool
	Usage          OpenAIUsage
	Err            error
}

func (a *Analyzer) AnalyzeAccount(ctx context.Context, accountID, fallbackUserID int64, force bool) (RunSummary, error) {
	var sum RunSummary
	if a == nil || a.AI == nil {
		return sum, nil
	}
	if a.Redis != nil && accountID > 0 {
		lockKey := fmt.Sprintf("lock:whatsapp_ai_account:%d", accountID)
		ok, lerr := a.Redis.SetNX(ctx, lockKey, "1", 5*time.Minute).Result()
		if lerr == nil && !ok {
			if force {
				return sum, fmt.Errorf("uma análise da IA já está em andamento para esta conta; aguarde alguns segundos")
			}
			return sum, nil
		}
		defer a.Redis.Del(context.Background(), lockKey)
	}
	settings, err := a.AI.GetSettings(ctx, accountID)
	if err != nil {
		return sum, err
	}
	if !force && !settings.Enabled {
		return sum, nil
	}

	apiKey := a.AI.ResolveOpenAIKey(ctx, accountID, fallbackUserID)
	if strings.TrimSpace(apiKey) == "" {
		msg := "Chave da OpenAI não configurada (adicione em Configurações > Meu Perfil)."
		slog.Warn("whatsapp ai skipped: missing openai api key", "account_id", accountID)
		_ = a.AI.RecordRunResult(ctx, accountID, 0, 0, 0, msg)
		if force {
			return sum, errors.New(msg)
		}
		return sum, nil
	}

	if a.CRM != nil {
		_ = a.CRM.EnsureDefaultStages(ctx, accountID)
	}
	qualStageID, saleStageID := a.AI.ResolveTargetStages(ctx, accountID, settings.QualifiedStageID, settings.SaleStageID)
	var qualStage, saleStage *domain.CRMStage
	if a.CRM != nil && qualStageID > 0 {
		qualStage, _ = a.CRM.GetStageByID(ctx, qualStageID, accountID)
	}
	if a.CRM != nil && saleStageID > 0 {
		saleStage, _ = a.CRM.GetStageByID(ctx, saleStageID, accountID)
	}

	candidates, err := a.AI.ListCandidateChats(ctx, accountID, 40)
	if err != nil {
		_ = a.AI.RecordRunResult(ctx, accountID, 0, 0, 0, "Falha ao listar conversas para IA: "+err.Error())
		return sum, err
	}

	sysPrompt := BuildStaticSystemPrompt(settings.BasePrompt, settings.LearnedRules)
	now := time.Now()
	var (
		mu        sync.Mutex
		wg        sync.WaitGroup
		fatalStop atomic.Bool
		sem       = make(chan struct{}, aiChatWorkerConcurrency)
	)

	for _, cand := range candidates {
		if cand.HasRecentPendingMedia && !force {
			sum.SkippedMedia++
			continue
		}
		if shouldDeferForDebounce(cand, settings.DebounceMinutes, now, force) {
			sum.SkippedDebounce++
			continue
		}
		if ctx.Err() != nil || fatalStop.Load() {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(c repo.AIChatCandidate) {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil || fatalStop.Load() {
				return
			}
			out := a.analyzeSingleChat(ctx, apiKey, settings.Model, sysPrompt, qualStage, saleStage, qualStageID, saleStageID, c, force)
			mu.Lock()
			defer mu.Unlock()
			if out.Err != nil {
				sum.Errors++
				sum.LastError = humanizeOpenAIError(out.Err)
				var httpErr *openAIHTTPError
				if errors.As(out.Err, &httpErr) && httpErr.isFatalAccountError() {
					fatalStop.Store(true)
				}
				return
			}
			if out.Skipped {
				sum.SkippedPrefilter++
				return
			}
			if out.Analyzed {
				sum.AnalyzedChats++
				sum.Qualifications += out.Qualifications
				sum.Sales += out.Sales
				sum.PromptTokens += out.Usage.PromptTokens
				sum.CachedTokens += out.Usage.CachedTokens
				sum.CompletionTokens += out.Usage.CompletionTokens
			}
		}(cand)
	}
	wg.Wait()

	recordedErr := ""
	if sum.Errors > 0 {
		recordedErr = sum.LastError
	}
	_ = a.AI.RecordRunTelemetry(ctx, accountID, repo.AIRunTelemetry{
		Analyzed:         sum.AnalyzedChats,
		Qualified:        sum.Qualifications,
		Sales:            sum.Sales,
		Skipped:          sum.SkippedPrefilter,
		PromptTokens:     sum.PromptTokens,
		CachedTokens:     sum.CachedTokens,
		CompletionTokens: sum.CompletionTokens,
		LastError:        recordedErr,
	})
	if force && sum.AnalyzedChats == 0 && sum.Errors > 0 && sum.LastError != "" {
		return sum, errors.New(sum.LastError)
	}
	return sum, nil
}
