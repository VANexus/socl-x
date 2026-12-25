package jwxt

import (
	"context"
	"log"
	"math/rand/v2"
	"sync"
	"time"

	"socl-x/internal/auth"
	"socl-x/internal/store"
	"socl-x/internal/telemetry"
)

type KeepAlive struct {
	store  *store.Store
	vault  *auth.Vault
	client *Client
	hub    *telemetry.Hub
}

func NewKeepAlive(s *store.Store, v *auth.Vault, c *Client, h *telemetry.Hub) *KeepAlive {
	return &KeepAlive{store: s, vault: v, client: c, hub: h}
}

func (k *KeepAlive) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			jitter := time.Duration(rand.IntN(30)) * time.Second
			select {
			case <-ctx.Done():
				return
			case <-time.After(3*time.Minute + jitter):
				k.pingAll(ctx)
			}
		}
	})
	wg.Wait()
}

func (k *KeepAlive) pingAll(ctx context.Context) {
	accounts, err := k.store.ListActiveJwxtAccounts(ctx)
	if err != nil {
		log.Printf("keepalive list accounts: %v", err)
		return
	}
	for _, acc := range accounts {
		cookie, err := k.vault.Decrypt(acc.SessionCookieCiphertext)
		if err != nil || cookie == "" {
			continue
		}
		ok, msg := k.client.CheckSession(ctx, cookie)
		now := time.Now().UnixMilli()
		if ok {
			_ = k.store.UpdateJwxtStatus(ctx, acc.UserID, "active", "", now)
			k.hub.Publish(acc.UserID, "session_heartbeat", map[string]any{
				"status":     "active",
				"verifiedAt": now,
				"message":    msg,
			})
		} else {
			_ = k.store.UpdateJwxtStatus(ctx, acc.UserID, "expired", msg, now)
			k.hub.Publish(acc.UserID, "session_expired", map[string]any{
				"status":     "expired",
				"verifiedAt": now,
				"message":    msg,
			})
		}
	}
}
