package whatsappai

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

const (
	cycleLockKey        = "lock:whatsapp_ai_global_cycle"
	lastCycleRedisKey   = "whatsapp_ai:last_global_cycle_unix"
	schedulerCheckTick  = 1 * time.Minute
	schedulerBootDelay  = 45 * time.Second
)

type Scheduler struct {
	Analyzer    *Analyzer
	lastCycleAt time.Time
}

func (s *Scheduler) Run(ctx context.Context) {
	if s == nil || s.Analyzer == nil || s.Analyzer.AI == nil {
		return
	}

	slog.Info("whatsapp ai scheduler started", "check_tick", schedulerCheckTick.String())

	initialTimer := time.NewTimer(schedulerBootDelay)
	defer initialTimer.Stop()

	select {
	case <-ctx.Done():
		return
	case <-initialTimer.C:
		s.maybeRunCycle(ctx)
	}

	ticker := time.NewTicker(schedulerCheckTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.maybeRunCycle(ctx)
		}
	}
}

func (s *Scheduler) maybeRunCycle(ctx context.Context) {
	if util.IsShardHalted() {
		return
	}
	cfg, err := s.Analyzer.AI.GetGlobalConfig(ctx)
	intervalMin := domain.DefaultAIIntervalMinutes
	if err == nil {
		intervalMin = domain.NormalizeAIIntervalMinutes(cfg.IntervalMinutes)
	}
	interval := time.Duration(intervalMin) * time.Minute

	lastAt := s.resolveLastCycleAt(ctx)
	if !lastAt.IsZero() && time.Since(lastAt) < interval {
		return
	}
	s.runCycle(ctx, interval)
}

func (s *Scheduler) resolveLastCycleAt(ctx context.Context) time.Time {
	if s.Analyzer.Redis != nil {
		if raw, err := s.Analyzer.Redis.Get(ctx, lastCycleRedisKey).Result(); err == nil && raw != "" {
			if sec, perr := strconv.ParseInt(raw, 10, 64); perr == nil && sec > 0 {
				return time.Unix(sec, 0)
			}
		}
	}
	return s.lastCycleAt
}

func (s *Scheduler) recordLastCycleAt(now time.Time) {
	s.lastCycleAt = now
	if s.Analyzer.Redis != nil {
		_ = s.Analyzer.Redis.Set(context.Background(), lastCycleRedisKey, strconv.FormatInt(now.Unix(), 10), 48*time.Hour).Err()
	}
}

func (s *Scheduler) runCycle(ctx context.Context, interval time.Duration) {
	if s.Analyzer.Redis != nil {
		ok, err := s.Analyzer.Redis.SetNX(ctx, cycleLockKey, "1", 12*time.Minute).Result()
		if err == nil && !ok {
			return
		}
		defer s.Analyzer.Redis.Del(context.Background(), cycleLockKey)
	}

	s.recordLastCycleAt(time.Now())

	accountIDs, err := s.Analyzer.AI.ListEnabledAccounts(ctx)
	if err != nil {
		slog.Warn("whatsapp ai list enabled accounts failed", "error", err)
		return
	}
	for _, accID := range accountIDs {
		if ctx.Err() != nil || util.IsShardHalted() {
			return
		}
		sum, aerr := s.Analyzer.AnalyzeAccount(ctx, accID, 0, false)
		if aerr != nil {
			slog.Warn("whatsapp ai cycle error", "account_id", accID, "error", aerr)
			continue
		}
		if sum.AnalyzedChats > 0 || sum.SkippedPrefilter > 0 || sum.Errors > 0 {
			slog.Info("whatsapp ai cycle completed",
				"account_id", accID,
				"interval_min", int(interval.Minutes()),
				"analyzed_chats", sum.AnalyzedChats,
				"skipped_prefilter", sum.SkippedPrefilter,
				"skipped_debounce", sum.SkippedDebounce,
				"qualifications", sum.Qualifications,
				"sales", sum.Sales,
				"prompt_tokens", sum.PromptTokens,
				"cached_tokens", sum.CachedTokens,
				"completion_tokens", sum.CompletionTokens,
				"errors", sum.Errors,
				"last_error", sum.LastError,
			)
		}
	}
}
