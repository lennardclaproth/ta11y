package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/date"
	"github.com/lennardclaproth/ta11y/internal/logging"
	"github.com/lennardclaproth/ta11y/internal/money"
)

// TransactionFilter narrows transactions. Every field is optional and they combine with
// AND, except that untagged widens the tags list ("untagged or one of these tags").
type TransactionFilter struct {
	Query       string   `json:"query,omitempty" jsonschema:"Case-insensitive text matched against description, note and tag"`
	Description string   `json:"description,omitempty" jsonschema:"Case-insensitive text the description must contain"`
	Note        string   `json:"note,omitempty" jsonschema:"Case-insensitive text the note must contain"`
	Source      string   `json:"source,omitempty" jsonschema:"Case-insensitive text the source (bank) must contain"`
	Direction   string   `json:"direction,omitempty" jsonschema:"in for incoming money, out for outgoing money"`
	Tags        []string `json:"tags,omitempty" jsonschema:"Only transactions carrying one of these tags (case-insensitive)"`
	Untagged    bool     `json:"untagged,omitempty" jsonschema:"Only transactions without a tag (or with one of tags, if given)"`
	TagSource   string   `json:"tag_source,omitempty" jsonschema:"Only tagged transactions whose tag was set by: user (in the ta11y app) or connector (by an AI client)"`
	HideIgnored bool     `json:"hide_ignored,omitempty" jsonschema:"Leave out transactions that are ignored for the cashflow totals"`
	Purposes    []string `json:"purposes,omitempty" jsonschema:"Only transactions whose goal purpose is one of: income, wealth, none"`
	From        string   `json:"from,omitempty" jsonschema:"First date, YYYY-MM-DD, inclusive"`
	To          string   `json:"to,omitempty" jsonschema:"Last date, YYYY-MM-DD, inclusive"`
	ImportID    string   `json:"import_id,omitempty" jsonschema:"Only transactions that arrived with this import (UUID)"`
}

// toFilters validates the filter and maps it to the feature's filters for accountID.
func (f TransactionFilter) toFilters(accountID uuid.UUID) (cashflow.TransactionFilters, error) {
	direction, err := cashflow.ParseDirection(f.Direction)
	if err != nil {
		return cashflow.TransactionFilters{}, err
	}
	tagSource, err := cashflow.ParseTagSource(f.TagSource)
	if err != nil {
		return cashflow.TransactionFilters{}, err
	}
	purposes, err := cashflow.SplitPurposes(strings.Join(f.Purposes, ","))
	if err != nil {
		return cashflow.TransactionFilters{}, err
	}
	from, to, err := date.ParseFromTo(f.From, f.To)
	if err != nil {
		return cashflow.TransactionFilters{}, err
	}
	var importID *uuid.UUID
	if raw := strings.TrimSpace(f.ImportID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return cashflow.TransactionFilters{}, errors.New("import_id must be a valid UUID")
		}
		importID = &parsed
	}
	untagged := f.Untagged
	hideIgnored := f.HideIgnored
	return cashflow.TransactionFilters{
		AccountID:   accountID,
		Query:       f.Query,
		Description: f.Description,
		Note:        f.Note,
		Source:      f.Source,
		Direction:   direction,
		Tags:        cashflow.SplitTags(strings.Join(f.Tags, ",")),
		Untagged:    &untagged,
		TagSource:   tagSource,
		HideIgnored: &hideIgnored,
		Purposes:    purposes,
		ImportID:    importID,
		From:        from,
		To:          to,
	}, nil
}

// Transaction is one cashflow transaction as tools return it.
type Transaction struct {
	ID              string  `json:"id"`
	Date            string  `json:"date" jsonschema:"YYYY-MM-DD"`
	Description     string  `json:"description"`
	Note            string  `json:"note"`
	Source          string  `json:"source" jsonschema:"The bank or source the transaction came from"`
	Amount          string  `json:"amount" jsonschema:"Amount in euro, always positive; see direction"`
	Direction       string  `json:"direction" jsonschema:"in or out"`
	Tag             string  `json:"tag" jsonschema:"Empty when untagged"`
	TagSource       string  `json:"tag_source" jsonschema:"Who set the tag: user or connector"`
	TagSourceClient *string `json:"tag_source_client" jsonschema:"The connected app that set the tag, null when the user did"`
	Ignored         bool    `json:"ignored" jsonschema:"Ignored transactions do not count towards the cashflow totals"`
	Purpose         string  `json:"purpose" jsonschema:"income, wealth or empty"`
}

func toTransaction(tx *cashflow.Transaction) Transaction {
	return Transaction{
		ID:              tx.ID.String(),
		Date:            tx.Date.Format(time.DateOnly),
		Description:     tx.Description,
		Note:            tx.Note,
		Source:          tx.Source,
		Amount:          formatAmount(tx.AmountCents),
		Direction:       string(tx.Direction),
		Tag:             tx.Tag,
		TagSource:       string(tx.TagSource),
		TagSourceClient: tx.TagSourceClientName,
		Ignored:         tx.Ignored,
		Purpose:         string(tx.Purpose),
	}
}

// formatAmount renders a money amount in euro with two decimals.
func formatAmount(amount money.Price) string {
	return fmt.Sprintf("%.2f", amount.Float64())
}

// parseIDs reads transaction ids, refusing an empty or oversized list.
func parseIDs(raw []string) ([]uuid.UUID, error) {
	if len(raw) == 0 {
		return nil, errors.New("ids must name at least one transaction")
	}
	if len(raw) > maxIDsPerCall {
		return nil, fmt.Errorf("at most %d ids per call", maxIDsPerCall)
	}
	// Repeated ids are dropped, so the matched count a tool reports is the number of
	// distinct transactions it addressed.
	ids := make([]uuid.UUID, 0, len(raw))
	seen := make(map[uuid.UUID]bool, len(raw))
	for _, value := range raw {
		id, err := uuid.Parse(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("%q is not a transaction id", value)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// maxIDsPerCall bounds one selection; larger batches go by filter.
const maxIDsPerCall = 500

// failure logs an unexpected error and returns a generic one for the model, so database
// details never reach the client.
func failure(ctx context.Context, log logging.Logger, operation string, err error) error {
	log.Error(ctx, "mcp: "+operation+" failed", err)
	return fmt.Errorf("%s failed; try again later", operation)
}
