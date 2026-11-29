package repo

import (
	"context"
	"strings"
	"time"
)

// DashboardRefundItem representa um estorno listado ao clicar no card Reembolso da Dashboard.
type DashboardRefundItem struct {
	ID            int64     `json:"id"`
	PixelName     string    `json:"pixel_name"`
	Gateway       string    `json:"gateway"`
	OrderID       string    `json:"order_id"`
	RefundType    string    `json:"refund_type"`
	Amount        float64   `json:"amount"`
	Currency      string    `json:"currency"`
	ProductName   string    `json:"product_name"`
	RefundedAt    time.Time `json:"refunded_at"`
	CustomerName  string    `json:"customer_name"`
	CustomerEmail string    `json:"customer_email"`
	CustomerPhone string    `json:"customer_phone"`
	ExternalID    string    `json:"external_id"`
}

// purchaseNotRefundedSQL garante que eventos Purchase já reembolsados/contestados
// em sale_refunds sejam excluídos das contagens e faturamento de vendas.
func purchaseNotRefundedSQL(alias string) string {
	return `NOT EXISTS (
		SELECT 1 FROM sale_refunds sr
		WHERE sr.account_id = ` + alias + `.account_id
		  AND (
			(sr.original_event_id <> '' AND sr.original_event_id = ` + alias + `.event_id)
			OR (sr.order_id <> '' AND (
				` + alias + `.event_id = sr.order_id
				OR ` + alias + `.event_id LIKE sr.order_id || ':%'
				OR ` + alias + `.event_id = 'pur_' || sr.order_id
				OR COALESCE(` + alias + `.input_json->>'order_id', '') = sr.order_id
			))
		  )
	)`
}

func buildRefundStatsWhere(f StatsFilter) (string, string, []any) {
	args := []any{}
	conds := []string{"1=1"}
	idx := 0
	add := func(v any) string {
		args = append(args, v)
		idx++
		return "$" + itoa(idx)
	}
	if !f.From.IsZero() {
		conds = append(conds, "sr.refunded_at >= "+add(f.From))
	}
	if !f.To.IsZero() {
		conds = append(conds, "sr.refunded_at < "+add(f.To))
	}
	if f.PixelName != "" {
		conds = append(conds, "sr.pixel_name = "+add(f.PixelName))
	}
	if f.AccountID != 0 {
		conds = append(conds, "sr.account_id = "+add(f.AccountID))
	}
	joinClause := ""
	if srcCond := strings.TrimSpace(trafficSourceUserCond(f.TrafficSource, "u.")); srcCond != "" {
		joinClause = " JOIN tracked_users u ON u.id = sr.tracked_user_id"
		conds = append(conds, srcCond)
	}
	return joinClause, "WHERE " + strings.Join(conds, " AND "), args
}

func (s *StatsRepo) queryPeriodRefundTotals(ctx context.Context, f StatsFilter) (totalCount, cbCount int64, totalAmt, cbAmt float64) {
	joinClause, where, args := buildRefundStatsWhere(f)
	q := `
		SELECT
			COALESCE(COUNT(*), 0),
			COALESCE(COUNT(*) FILTER (WHERE sr.refund_type = 'chargeback'), 0),
			COALESCE(SUM(sr.amount), 0),
			COALESCE(SUM(sr.amount) FILTER (WHERE sr.refund_type = 'chargeback'), 0)
		FROM sale_refunds sr` + joinClause + ` ` + where
	_ = s.pool.QueryRow(ctx, q, args...).Scan(&totalCount, &cbCount, &totalAmt, &cbAmt)
	return
}

func (s *StatsRepo) populatePeriodRefunds(ctx context.Context, f StatsFilter, out *Overview) {
	if out == nil {
		return
	}
	out.RefundCount, out.ChargebackCount, out.RefundAmount, out.ChargebackAmount = s.queryPeriodRefundTotals(ctx, f)
	// TotalRevenue já exclui vendas presentes em sale_refunds via purchaseNotRefundedSQL.
	out.NetRevenue = out.TotalRevenue
}

// ListPeriodRefunds lista os estornos do período filtrado para detalhamento no modal da Dashboard.
func (s *StatsRepo) ListPeriodRefunds(ctx context.Context, f StatsFilter, limit int) ([]DashboardRefundItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	_, where, args := buildRefundStatsWhere(f)
	limitIdx := "$" + itoa(len(args)+1)
	args = append(args, limit)

	// Usa LEFT JOIN por padrão e INNER JOIN apenas quando há filtro de fonte de tráfego
	joinType := "LEFT JOIN"
	if strings.TrimSpace(trafficSourceUserCond(f.TrafficSource, "u.")) != "" {
		joinType = "JOIN"
	}

	q := `
		SELECT
			sr.id, sr.pixel_name, sr.gateway, sr.order_id, sr.refund_type,
			COALESCE(sr.amount, 0), COALESCE(NULLIF(sr.currency, ''), 'BRL'),
			COALESCE(sr.product_name, ''), sr.refunded_at,
			TRIM(COALESCE(u.first_name, '') || ' ' || COALESCE(u.last_name, '')),
			COALESCE(u.email, ''), COALESCE(u.phone, ''), COALESCE(u.external_id, '')
		FROM sale_refunds sr
		` + joinType + ` tracked_users u ON u.id = sr.tracked_user_id
		` + where + `
		ORDER BY sr.refunded_at DESC, sr.id DESC
		LIMIT ` + limitIdx

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]DashboardRefundItem, 0, 16)
	for rows.Next() {
		var it DashboardRefundItem
		if err := rows.Scan(
			&it.ID, &it.PixelName, &it.Gateway, &it.OrderID, &it.RefundType,
			&it.Amount, &it.Currency, &it.ProductName, &it.RefundedAt,
			&it.CustomerName, &it.CustomerEmail, &it.CustomerPhone, &it.ExternalID,
		); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}
