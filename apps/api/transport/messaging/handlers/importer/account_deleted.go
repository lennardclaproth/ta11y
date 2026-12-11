package importer

import (
	"context"

	"github.com/lennardclaproth/ta11y/internal/account"
	"github.com/lennardclaproth/ta11y/internal/eventbus"
	"github.com/lennardclaproth/ta11y/internal/importer"
	"github.com/lennardclaproth/ta11y/internal/logging"
)

// AccountDeletedHandler removes the stored uploads of an erased account's unfinished
// imports. Their records went with the account, so no import job will reach them.
type AccountDeletedHandler struct {
	commands *importer.Commands
	logger   logging.Logger
}

// NewAccountDeletedHandler constructs an AccountDeletedHandler.
func NewAccountDeletedHandler(commands *importer.Commands, logger logging.Logger) *AccountDeletedHandler {
	return &AccountDeletedHandler{commands: commands, logger: logger}
}

// Handle removes the uploads the deleted account left behind.
func (h *AccountDeletedHandler) Handle(ctx context.Context, evt account.Deleted, _ eventbus.Metadata) error {
	if len(evt.Uploads) == 0 {
		return nil
	}
	if err := h.commands.DiscardUploads(evt.Uploads); err != nil {
		if h.logger != nil {
			h.logger.Error(ctx, "removing a deleted account's uploads failed", err, "account_id", evt.AccID.String())
		}
		return err
	}
	return nil
}
