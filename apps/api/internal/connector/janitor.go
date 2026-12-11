package connector

import (
	"context"
	"time"

	"github.com/lennardclaproth/ta11y/internal/logging"
)

const (
	// SweepInterval is how often lapsed codes and tokens are removed.
	SweepInterval = 6 * time.Hour
	// UnusedClientTTL is how long a registered client is kept that no signed-in person
	// was ever shown and that never got a grant. Registration is open, so abandoned and
	// bogus registrations would otherwise pile up.
	UnusedClientTTL = 7 * 24 * time.Hour
)

// ExpiredCredentialDeleter removes codes and tokens that lapsed before a cutoff, and
// clients that were never connected.
type ExpiredCredentialDeleter interface {
	DeleteExpiredCredentials(ctx context.Context, before time.Time) (int64, error)
	DeleteUnusedClients(ctx context.Context, createdBefore time.Time) (int64, error)
}

// SweepExpiredCredentials periodically deletes lapsed codes and tokens, and clients
// that were never connected, until ctx is cancelled. Expiry is already enforced when a credential is presented, so this is
// housekeeping: a failed sweep is logged and retried, never fatal.
func SweepExpiredCredentials(ctx context.Context, deleter ExpiredCredentialDeleter, log logging.Logger) {
	ticker := time.NewTicker(SweepInterval)
	defer ticker.Stop()

	sweep := func() {
		now := time.Now().UTC()
		removed, err := deleter.DeleteExpiredCredentials(ctx, now)
		if err != nil {
			log.Warn(ctx, "failed sweeping expired connector credentials", "error", err.Error())
		} else if removed > 0 {
			log.Info(ctx, "swept expired connector credentials", "removed", removed)
		}
		clients, err := deleter.DeleteUnusedClients(ctx, now.Add(-UnusedClientTTL))
		if err != nil {
			log.Warn(ctx, "failed sweeping unused connector clients", "error", err.Error())
		} else if clients > 0 {
			log.Info(ctx, "swept unused connector clients", "removed", clients)
		}
	}

	sweep()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}
