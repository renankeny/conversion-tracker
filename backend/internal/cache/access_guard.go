package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	accessRedisTTL = 5 * time.Minute
	accessLocalTTL = 30 * time.Second
)

// AccessState armazena o estado de pausa de uma empresa ou usuário.
type AccessState struct {
	Enabled bool   `json:"enabled"`
	Name    string `json:"name,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type cachedAccessEntry struct {
	state     AccessState
	expiresAt time.Time
}

// AccessGuard centraliza a checagem de empresas e usuários pausados com cache local + Redis + Pub/Sub.
type AccessGuard struct {
	pool     *pgxpool.Pool
	rdb      *redis.Client
	mu       sync.RWMutex
	accounts map[int64]cachedAccessEntry
	users    map[int64]cachedAccessEntry
}

func NewAccessGuard(pool *pgxpool.Pool, rdb *redis.Client) *AccessGuard {
	return &AccessGuard{
		pool:     pool,
		rdb:      rdb,
		accounts: make(map[int64]cachedAccessEntry),
		users:    make(map[int64]cachedAccessEntry),
	}
}

func accountAccessKey(id int64) string { return fmt.Sprintf("access:acc:%d", id) }
func userAccessKey(id int64) string    { return fmt.Sprintf("access:usr:%d", id) }

func (g *AccessGuard) IsAccountEnabled(ctx context.Context, accountID int64) bool {
	return g.GetAccountState(ctx, accountID).Enabled
}

func (g *AccessGuard) IsUserEnabled(ctx context.Context, userID int64) bool {
	return g.GetUserState(ctx, userID).Enabled
}

func (g *AccessGuard) GetAccountState(ctx context.Context, accountID int64) AccessState {
	if g == nil || accountID <= 0 {
		return AccessState{Enabled: true}
	}
	if st, ok := g.loadLocal(true, accountID); ok {
		return st
	}
	if st, ok := g.loadRedis(ctx, accountAccessKey(accountID)); ok {
		g.storeLocal(true, accountID, st)
		return st
	}
	if g.pool == nil {
		return AccessState{Enabled: true}
	}
	var st AccessState
	err := g.pool.QueryRow(
		ctx,
		`SELECT enabled, COALESCE(name, ''), COALESCE(pause_reason, '') FROM accounts WHERE id = $1`,
		accountID,
	).Scan(&st.Enabled, &st.Name, &st.Reason)
	if err != nil {
		return AccessState{Enabled: true}
	}
	g.storeLocal(true, accountID, st)
	g.storeRedis(ctx, accountAccessKey(accountID), st)
	return st
}

func (g *AccessGuard) GetUserState(ctx context.Context, userID int64) AccessState {
	if g == nil || userID <= 0 {
		return AccessState{Enabled: true}
	}
	if st, ok := g.loadLocal(false, userID); ok {
		return st
	}
	if st, ok := g.loadRedis(ctx, userAccessKey(userID)); ok {
		g.storeLocal(false, userID, st)
		return st
	}
	if g.pool == nil {
		return AccessState{Enabled: true}
	}
	var st AccessState
	err := g.pool.QueryRow(
		ctx,
		`SELECT COALESCE(enabled, TRUE), COALESCE(name, ''), COALESCE(pause_reason, '') FROM admin_users WHERE id = $1`,
		userID,
	).Scan(&st.Enabled, &st.Name, &st.Reason)
	if err != nil {
		return AccessState{Enabled: true}
	}
	g.storeLocal(false, userID, st)
	g.storeRedis(ctx, userAccessKey(userID), st)
	return st
}

// SetAccountEnabled atualiza imediatamente o cache local/Redis e notifica API + Worker via Pub/Sub.
func (g *AccessGuard) SetAccountEnabled(ctx context.Context, accountID int64, enabled bool, name, reason string) {
	if g == nil || accountID <= 0 {
		return
	}
	st := AccessState{Enabled: enabled, Name: strings.TrimSpace(name), Reason: strings.TrimSpace(reason)}
	if enabled {
		st.Reason = ""
	}
	g.storeLocal(true, accountID, st)
	g.storeRedis(ctx, accountAccessKey(accountID), st)
	PublishInvalidate(ctx, g.rdb, InvalidateEvent{Kind: "account_access", AccountID: accountID})
}

// SetUserEnabled atualiza imediatamente o cache local/Redis e notifica API + Worker via Pub/Sub.
func (g *AccessGuard) SetUserEnabled(ctx context.Context, userID int64, enabled bool, name, reason string) {
	if g == nil || userID <= 0 {
		return
	}
	st := AccessState{Enabled: enabled, Name: strings.TrimSpace(name), Reason: strings.TrimSpace(reason)}
	if enabled {
		st.Reason = ""
	}
	g.storeLocal(false, userID, st)
	g.storeRedis(ctx, userAccessKey(userID), st)
	PublishInvalidate(ctx, g.rdb, InvalidateEvent{Kind: "user_access", UserID: userID})
}

func (g *AccessGuard) InvalidateAccount(accountID int64) {
	if g == nil || accountID <= 0 {
		return
	}
	g.mu.Lock()
	delete(g.accounts, accountID)
	g.mu.Unlock()
}

func (g *AccessGuard) InvalidateUser(userID int64) {
	if g == nil || userID <= 0 {
		return
	}
	g.mu.Lock()
	delete(g.users, userID)
	g.mu.Unlock()
}

func (g *AccessGuard) loadLocal(isAccount bool, id int64) (AccessState, bool) {
	g.mu.RLock()
	m := g.users
	if isAccount {
		m = g.accounts
	}
	entry, ok := m[id]
	g.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return AccessState{}, false
	}
	return entry.state, true
}

func (g *AccessGuard) storeLocal(isAccount bool, id int64, st AccessState) {
	g.mu.Lock()
	entry := cachedAccessEntry{state: st, expiresAt: time.Now().Add(accessLocalTTL)}
	m := g.users
	if isAccount {
		m = g.accounts
	}
	m[id] = entry
	g.mu.Unlock()
}

func (g *AccessGuard) loadRedis(ctx context.Context, key string) (AccessState, bool) {
	if g.rdb == nil {
		return AccessState{}, false
	}
	raw, err := g.rdb.Get(ctx, key).Bytes()
	if err != nil || len(raw) == 0 {
		return AccessState{}, false
	}
	var st AccessState
	if json.Unmarshal(raw, &st) != nil {
		return AccessState{}, false
	}
	return st, true
}

func (g *AccessGuard) storeRedis(ctx context.Context, key string, st AccessState) {
	if g.rdb == nil {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = g.rdb.Set(ctx, key, raw, accessRedisTTL).Err()
	}
}
