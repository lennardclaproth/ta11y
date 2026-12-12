package account

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/eventbus"
)

// CommandStore persists account mutations.
type CommandStore interface {
	Create(ctx context.Context, acc *Account) error
	SetEmail(ctx context.Context, id uuid.UUID, email string) error
	// Delete erases the account and everything held for it, or returns ErrAccountNotFound.
	// It returns the stored uploads of the account's unfinished imports: their records are
	// gone, so nothing else will remove the files.
	Delete(ctx context.Context, id uuid.UUID) (uploads []string, err error)
}

// Commands exposes account write-side use cases.
type Commands struct {
	c CommandStore
	b eventbus.Bus
}

// NewCommands creates account write-side use cases.
func NewCommands(c CommandStore, b eventbus.Bus) *Commands {
	return &Commands{c: c, b: b}
}

// Create persists an account and publishes a Created event when a
// publisher is configured.
//
// The id argument is optional. If id is nil or uuid.Nil, Create generates a new
// UUID for the account.
//
// The externalID argument is optional and can be used to store an identifier
// from an external system, such as Google or Entra ID.
//
// The name argument is required and must not be empty or whitespace.
func (c *Commands) Create(ctx context.Context, id *uuid.UUID, externalID *string, name string, options ...AccountOption) (*uuid.UUID, error) {
	acc, err := NewAccount(name, id, externalID, options...)
	if err != nil {
		return nil, fmt.Errorf("create: failed to create new account")
	}
	if err := c.c.Create(ctx, acc); err != nil {
		return nil, fmt.Errorf("create: failed to create account: %w", err)
	}
	if c.b != nil {
		_ = c.b.Publish(ctx, TopicCreated, Created{AccID: acc.ID})
	}
	return &acc.ID, nil
}

// SetEmail attaches an email to an existing account, normalized to lowercase. It
// returns ErrAccountAlreadyExists when another account already holds the address, and
// ErrAccountEmailRequired when the email is blank.
func (c *Commands) SetEmail(ctx context.Context, id uuid.UUID, email string) error {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if normalized == "" {
		return ErrAccountEmailRequired
	}
	if err := c.c.SetEmail(ctx, id, normalized); err != nil {
		return fmt.Errorf("set email: %w", err)
	}
	return nil
}

// Delete erases an account and everything held for it: its sessions, identities, connected
// apps, ledger, portfolio, assets, wealth goal and import records. It is the erasure an
// administrator carries out on a person's request. actorID is the administrator; erasing
// the account they are signed in with returns ErrCannotDeleteOwnAccount.
func (c *Commands) Delete(ctx context.Context, actorID, id uuid.UUID) error {
	if actorID == id {
		return ErrCannotDeleteOwnAccount
	}
	uploads, err := c.c.Delete(ctx, id)
	if err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if c.b != nil {
		if err := c.b.Publish(ctx, TopicDeleted, Deleted{AccID: id, Uploads: uploads}); err != nil {
			return fmt.Errorf("%w: %w", ErrDeletionNotAnnounced, err)
		}
	}
	return nil
}
