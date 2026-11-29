package repo

import (
	"strings"
	"testing"
	"time"
)

func TestPurchaseNotRefundedSQL(t *testing.T) {
	sql := purchaseNotRefundedSQL("se")
	expectedParts := []string{
		"NOT EXISTS",
		"FROM sale_refunds sr",
		"sr.account_id = se.account_id",
		"sr.original_event_id = se.event_id",
		"se.event_id = sr.order_id",
		"se.event_id LIKE sr.order_id || ':%'",
		"se.event_id = 'pur_' || sr.order_id",
		"COALESCE(se.input_json->>'order_id', '') = sr.order_id",
	}
	for _, part := range expectedParts {
		if !strings.Contains(sql, part) {
			t.Errorf("expected SQL to contain %q, got:\n%s", part, sql)
		}
	}
}

func TestBuildRefundStatsWhere(t *testing.T) {
	from := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)

	join, where, args := buildRefundStatsWhere(StatsFilter{
		AccountID:     42,
		PixelName:     "px-principal",
		From:          from,
		To:            to,
		TrafficSource: "meta",
	})

	if !strings.Contains(join, "JOIN tracked_users u ON u.id = sr.tracked_user_id") {
		t.Errorf("expected traffic source join, got %q", join)
	}
	if !strings.Contains(where, "sr.refunded_at >= $1") || !strings.Contains(where, "sr.refunded_at < $2") {
		t.Errorf("expected refunded_at window in where, got %q", where)
	}
	if !strings.Contains(where, "sr.pixel_name = $3") || !strings.Contains(where, "sr.account_id = $4") {
		t.Errorf("expected pixel and account filters in where, got %q", where)
	}
	if len(args) != 4 {
		t.Fatalf("expected 4 args, got %d", len(args))
	}
	if args[2] != "px-principal" || args[3] != int64(42) {
		t.Errorf("unexpected args: %#v", args)
	}
}

func TestBuildRefundStatsWhere_AllTrafficHasNoJoin(t *testing.T) {
	join, where, args := buildRefundStatsWhere(StatsFilter{
		AccountID:     7,
		TrafficSource: "all",
	})
	if join != "" {
		t.Errorf("expected empty join for traffic_source=all, got %q", join)
	}
	if !strings.Contains(where, "sr.account_id = $1") || len(args) != 1 {
		t.Errorf("unexpected where/args: %q %#v", where, args)
	}
}

func TestBuildGroupedWhere_ExcludeRefunded(t *testing.T) {
	whereExcluded, _ := buildGroupedWhere(ListFilter{
		AccountID:       10,
		EventNames:      []string{"Purchase"},
		ExcludeRefunded: true,
	})
	if !strings.Contains(whereExcluded, "NOT EXISTS") || !strings.Contains(whereExcluded, "sale_refunds") {
		t.Errorf("expected ExcludeRefunded condition in buildGroupedWhere, got:\n%s", whereExcluded)
	}

	whereIncluded, _ := buildGroupedWhere(ListFilter{
		AccountID:       10,
		EventNames:      []string{"Purchase"},
		ExcludeRefunded: false,
	})
	if strings.Contains(whereIncluded, "sale_refunds") {
		t.Errorf("did not expect sale_refunds filter when ExcludeRefunded=false, got:\n%s", whereIncluded)
	}
}
