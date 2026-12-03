package queue

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// whatsappDisconnectGracePeriod absorve reconexões da Evolution Go, incluindo
	// ReconnectClient (~5s), reinício de container (~25s) e back-off de StreamReplaced (60s).
	whatsappDisconnectGracePeriod = 75 * time.Second
	whatsappPendingDiscKeyPrefix  = "wa:disc_pending:"
	whatsappPendingDiscTTL        = 5 * time.Minute
)

var (
	pendingDisconnectMem     sync.Map
	evolutionVerifyRetryWait = 3 * time.Second
)

func whatsAppPendingDisconnectKey(instanceID int64) string {
	return fmt.Sprintf("%s%d", whatsappPendingDiscKeyPrefix, instanceID)
}

func markPendingWhatsAppDisconnect(ctx context.Context, rdb *redis.Client, instanceID, token int64) bool {
	key := whatsAppPendingDisconnectKey(instanceID)
	if rdb != nil {
		ok, err := rdb.SetNX(ctx, key, strconv.FormatInt(token, 10), whatsappPendingDiscTTL).Result()
		if err == nil {
			return ok
		}
	}
	_, loaded := pendingDisconnectMem.LoadOrStore(key, token)
	return !loaded
}

func hasPendingWhatsAppDisconnect(ctx context.Context, rdb *redis.Client, instanceID int64) bool {
	key := whatsAppPendingDisconnectKey(instanceID)
	if rdb != nil {
		n, err := rdb.Exists(ctx, key).Result()
		if err == nil {
			return n > 0
		}
	}
	_, ok := pendingDisconnectMem.Load(key)
	return ok
}

// matchesPendingWhatsAppDisconnect valida que o marcador pendente ainda pertence ao mesmo ciclo de queda.
func matchesPendingWhatsAppDisconnect(ctx context.Context, rdb *redis.Client, instanceID, token int64) bool {
	if token <= 0 {
		return hasPendingWhatsAppDisconnect(ctx, rdb, instanceID)
	}
	key := whatsAppPendingDisconnectKey(instanceID)
	if rdb != nil {
		val, err := rdb.Get(ctx, key).Result()
		if errors.Is(err, redis.Nil) {
			return false
		}
		if err == nil {
			return strings.TrimSpace(val) == strconv.FormatInt(token, 10)
		}
	}
	raw, ok := pendingDisconnectMem.Load(key)
	if !ok {
		return false
	}
	stored, ok := raw.(int64)
	return ok && stored == token
}

func clearPendingWhatsAppDisconnect(ctx context.Context, rdb *redis.Client, instanceID int64) {
	key := whatsAppPendingDisconnectKey(instanceID)
	pendingDisconnectMem.Delete(key)
	if rdb != nil {
		_ = rdb.Del(ctx, key).Err()
	}
}
