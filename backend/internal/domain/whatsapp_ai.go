package domain

import "time"

const (
	AIEventQualified = "qualified"
	AIEventPurchase  = "purchase"

	AIEventStatusActive    = "active"
	AIEventStatusContested = "contested"

	DefaultAIIntervalMinutes = 60
	DefaultAIDebounceMinutes = 15
)

type WhatsAppAIGlobalConfig struct {
	IntervalMinutes int       `json:"interval_minutes"`
	DebounceMinutes int       `json:"debounce_minutes"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func NormalizeAIIntervalMinutes(v int) int {
	switch v {
	case 15, 30, 60, 120, 240:
		return v
	}
	return DefaultAIIntervalMinutes
}

func NormalizeAIDebounceMinutes(v int) int {
	switch v {
	case 0, 10, 15, 30:
		return v
	}
	return DefaultAIDebounceMinutes
}

type AILearnedRule struct {
	ID          string    `json:"id"`
	EventType   string    `json:"event_type"`
	Rule        string    `json:"rule"`
	AuthorEmail string    `json:"author_email,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type AccountAISettings struct {
	AccountID             int64           `json:"account_id"`
	Enabled               bool            `json:"enabled"`
	HasOpenAIKey          bool            `json:"has_openai_key"`
	Model                 string          `json:"model"`
	IntervalMinutes       int             `json:"interval_minutes"`
	DebounceMinutes       int             `json:"debounce_minutes"`
	QualifiedStageID      *int64          `json:"qualified_stage_id"`
	SaleStageID           *int64          `json:"sale_stage_id"`
	BasePrompt            string          `json:"base_prompt"`
	DefaultPrompt         string          `json:"default_prompt,omitempty"`
	LearnedRules          []AILearnedRule `json:"learned_rules"`
	LastRunAt             *time.Time      `json:"last_run_at,omitempty"`
	LastError             string          `json:"last_error,omitempty"`
	LastAnalyzedCount     int             `json:"last_analyzed_count"`
	LastQualifiedCount    int             `json:"last_qualified_count"`
	LastSalesCount        int             `json:"last_sales_count"`
	LastSkippedCount      int             `json:"last_skipped_count"`
	LastPromptTokens      int             `json:"last_prompt_tokens"`
	LastCachedTokens      int             `json:"last_cached_tokens"`
	LastCompletionTokens  int             `json:"last_completion_tokens"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCachedTokens     int64           `json:"total_cached_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalSkippedChats     int64           `json:"total_skipped_chats"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

type WhatsAppAIEvent struct {
	ID                int64      `json:"id"`
	AccountID         int64      `json:"account_id"`
	ChatID            int64      `json:"chat_id"`
	CRMLeadID         *int64     `json:"crm_lead_id,omitempty"`
	TrackedUserID     *int64     `json:"tracked_user_id,omitempty"`
	EventType         string     `json:"event_type"`
	EvidenceMessageID *int64     `json:"evidence_message_id,omitempty"`
	Amount            float64    `json:"amount"`
	Currency          string     `json:"currency"`
	AIReason          string     `json:"ai_reason"`
	CRMPrevStageID    *int64     `json:"crm_prev_stage_id,omitempty"`
	CRMNewStageID     *int64     `json:"crm_new_stage_id,omitempty"`
	CRMPrevValue      float64    `json:"crm_prev_value"`
	DispatchedEventID string     `json:"dispatched_event_id,omitempty"`
	Deduplicated      bool       `json:"deduplicated"`
	Status            string     `json:"status"`
	ContestReason     string     `json:"contest_reason,omitempty"`
	ContestedByUserID *int64     `json:"contested_by_user_id,omitempty"`
	ContestedAt       *time.Time `json:"contested_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}
