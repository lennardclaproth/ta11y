package mcp

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/logging"
)

// TagTransactionsInput tags transactions by id.
type TagTransactionsInput struct {
	IDs []string `json:"ids" jsonschema:"Transaction ids from search_transactions, 1 to 500"`
	Tag string   `json:"tag" jsonschema:"The tag; reuse one from list_tags whenever it fits"`
}

// TagByFilterInput tags every transaction matching a filter.
type TagByFilterInput struct {
	Filter TransactionFilter `json:"filter" jsonschema:"Which transactions to tag; the same filter search_transactions takes"`
	Tag    string            `json:"tag" jsonschema:"The tag; reuse one from list_tags whenever it fits"`
}

// IgnoreTransactionsInput sets the ignored flag by id.
type IgnoreTransactionsInput struct {
	IDs     []string `json:"ids" jsonschema:"Transaction ids, 1 to 500"`
	Ignored *bool    `json:"ignored,omitempty" jsonschema:"true (default) to ignore, false to count them again"`
}

// IgnoreByFilterInput sets the ignored flag for every transaction matching a filter.
type IgnoreByFilterInput struct {
	Filter  TransactionFilter `json:"filter" jsonschema:"Which transactions to change; the same filter search_transactions takes"`
	Ignored *bool             `json:"ignored,omitempty" jsonschema:"true (default) to ignore, false to count them again"`
}

// SetPurposeInput sets the goal purpose by id.
type SetPurposeInput struct {
	IDs     []string `json:"ids" jsonschema:"Transaction ids, 1 to 500"`
	Purpose string   `json:"purpose" jsonschema:"income (incoming money only), wealth (outgoing money put towards wealth), or none to clear"`
}

// SetPurposeByFilterInput sets the goal purpose for every transaction matching a filter.
type SetPurposeByFilterInput struct {
	Filter  TransactionFilter `json:"filter" jsonschema:"Which transactions to change; the same filter search_transactions takes"`
	Purpose string            `json:"purpose" jsonschema:"income (incoming money only), wealth (outgoing money put towards wealth), or none to clear"`
}

// CreateIgnoreRuleInput creates an ignore rule.
type CreateIgnoreRuleInput struct {
	Name       string `json:"name" jsonschema:"A short name, at most 120 characters"`
	MatchField string `json:"match_field" jsonschema:"description or note"`
	Contains   string `json:"contains" jsonschema:"Text the field must contain, at least 3 characters, no % _ or backslash"`
	Direction  string `json:"direction,omitempty" jsonschema:"in or out; empty matches both"`
	Source     string `json:"source,omitempty" jsonschema:"Limit to this bank (exact source name); empty for all"`
}

// ApplyIgnoreRuleInput applies a rule to the transactions already in the ledger.
type ApplyIgnoreRuleInput struct {
	RuleID string `json:"rule_id" jsonschema:"The rule id from list_ignore_rules or create_ignore_rule"`
}

// UpdatedOutput reports how many transactions a mutation changed.
type UpdatedOutput struct {
	Matched int `json:"matched" jsonschema:"How many transactions were addressed"`
	Updated int `json:"updated" jsonschema:"How many were actually changed"`
}

// CreateIgnoreRuleOutput is the created rule.
type CreateIgnoreRuleOutput struct {
	Rule IgnoreRule `json:"rule"`
}

// ApplyIgnoreRuleOutput reports how many transactions a rule ignored.
type ApplyIgnoreRuleOutput struct {
	Ignored int `json:"ignored"`
}

// overwriting marks a tool that replaces what transactions carry (their tag, ignored
// state or purpose): destructive in MCP's sense, since the previous value is gone, but
// idempotent.
func overwriting() *sdk.ToolAnnotations {
	return &sdk.ToolAnnotations{DestructiveHint: boolPtr(true), IdempotentHint: true, OpenWorldHint: boolPtr(false)}
}

// filterWarning ends the description of every by-filter tool. The filter is not
// guarded, exactly as in the web app, so the model has to know what an empty one does.
const filterWarning = " An empty filter matches every transaction of the person; always narrow it and check the match with search_transactions (its total) first."

func ignoredValue(v *bool) bool {
	return v == nil || *v
}

func registerWriteTools(server *sdk.Server, log logging.Logger, deps Deps) {
	sdk.AddTool(server, &sdk.Tool{
		Name:  "tag_transactions",
		Title: "Tag transactions",
		Description: "Set the tag of one or more transactions by id, replacing any tag they had. Applies immediately, cannot be undone from here, and is recorded as set by this connector. " +
			"Reuse a tag from list_tags whenever one fits; create a new tag only when nothing does.",
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in TagTransactionsInput) (*sdk.CallToolResult, UpdatedOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		tag, err := cashflow.ParseTag(in.Tag)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		ids, err := parseIDs(in.IDs)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		updated, err := deps.CashflowCommands.TagByIDs(ctx, access.AccountID, ids, tag, taggedBy(access))
		if err != nil {
			return nil, UpdatedOutput{}, failure(ctx, log, "tag_transactions", err)
		}
		return nil, UpdatedOutput{Matched: len(ids), Updated: updated}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "tag_transactions_by_filter",
		Title: "Tag transactions by filter",
		Description: "Set the tag of every transaction matching a filter, replacing any tag they had -- for example every untagged transaction whose description contains a supermarket's name. " +
			"Applies immediately, cannot be undone from here, and is recorded as set by this connector. Reuse a tag from list_tags whenever one fits." + filterWarning,
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in TagByFilterInput) (*sdk.CallToolResult, UpdatedOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		tag, err := cashflow.ParseTag(in.Tag)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		filters, err := in.Filter.toFilters(access.AccountID)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		result, err := deps.CashflowCommands.TagByFilter(ctx, tag, access.AccountID, filters, taggedBy(access))
		if err != nil {
			return nil, UpdatedOutput{}, failure(ctx, log, "tag_transactions_by_filter", err)
		}
		return nil, UpdatedOutput{Matched: result.TotalMatched, Updated: result.UpdatedCount}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "ignore_transactions",
		Title:       "Ignore transactions",
		Description: "Mark transactions by id as ignored for the cashflow totals (for example transfers between the person's own accounts), or set ignored=false to count them again.",
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in IgnoreTransactionsInput) (*sdk.CallToolResult, UpdatedOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		ids, err := parseIDs(in.IDs)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		updated, err := deps.CashflowCommands.IgnoreByIDs(ctx, access.AccountID, ids, ignoredValue(in.Ignored))
		if err != nil {
			return nil, UpdatedOutput{}, failure(ctx, log, "ignore_transactions", err)
		}
		return nil, UpdatedOutput{Matched: len(ids), Updated: updated}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "ignore_transactions_by_filter",
		Title:       "Ignore transactions by filter",
		Description: "Mark every transaction matching a filter as ignored for the cashflow totals, or set ignored=false to count them again." + filterWarning,
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in IgnoreByFilterInput) (*sdk.CallToolResult, UpdatedOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		filters, err := in.Filter.toFilters(access.AccountID)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		updated, err := deps.CashflowCommands.IgnoreByFilter(ctx, filters, ignoredValue(in.Ignored))
		if err != nil {
			return nil, UpdatedOutput{}, failure(ctx, log, "ignore_transactions_by_filter", err)
		}
		return nil, UpdatedOutput{Matched: updated, Updated: updated}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "set_transaction_purpose",
		Title: "Set goal purpose",
		Description: "Set what transactions count as towards the monthly wealth goal: income (incoming money only), wealth (outgoing money put towards wealth), or none. " +
			"Transactions whose direction does not fit the purpose are left unchanged.",
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in SetPurposeInput) (*sdk.CallToolResult, UpdatedOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		purpose, err := cashflow.ParsePurpose(in.Purpose)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		ids, err := parseIDs(in.IDs)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		result, err := deps.CashflowCommands.MarkPurposeByIDs(ctx, access.AccountID, ids, purpose)
		if err != nil {
			return nil, UpdatedOutput{}, failure(ctx, log, "set_transaction_purpose", err)
		}
		return nil, UpdatedOutput{Matched: result.Matched, Updated: result.Updated}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "set_purpose_by_filter",
		Title:       "Set goal purpose by filter",
		Description: "Set the goal purpose (income, wealth or none) of every transaction matching a filter. Transactions whose direction does not fit the purpose are left unchanged." + filterWarning,
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in SetPurposeByFilterInput) (*sdk.CallToolResult, UpdatedOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		purpose, err := cashflow.ParsePurpose(in.Purpose)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		filters, err := in.Filter.toFilters(access.AccountID)
		if err != nil {
			return nil, UpdatedOutput{}, err
		}
		result, err := deps.CashflowCommands.MarkPurposeByFilter(ctx, access.AccountID, filters, purpose)
		if err != nil {
			return nil, UpdatedOutput{}, failure(ctx, log, "set_purpose_by_filter", err)
		}
		return nil, UpdatedOutput{Matched: result.Matched, Updated: result.Updated}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "create_ignore_rule",
		Title: "Create ignore rule",
		Description: "Create a rule that ignores transactions whose description or note contains some text, on every future import. " +
			"It does not touch transactions already in the ledger; call apply_ignore_rule for that.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)},
	}, func(ctx context.Context, req *sdk.CallToolRequest, in CreateIgnoreRuleInput) (*sdk.CallToolResult, CreateIgnoreRuleOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, CreateIgnoreRuleOutput{}, err
		}
		draft, err := cashflow.NewIgnoreRuleDraft(in.Name, in.MatchField, in.Contains, in.Direction, in.Source, true)
		if err != nil {
			return nil, CreateIgnoreRuleOutput{}, err
		}
		rule, err := deps.CashflowCommands.CreateIgnoreRule(ctx, access.AccountID, draft)
		if err != nil {
			return nil, CreateIgnoreRuleOutput{}, failure(ctx, log, "create_ignore_rule", err)
		}
		return nil, CreateIgnoreRuleOutput{Rule: toIgnoreRule(rule)}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "apply_ignore_rule",
		Title:       "Apply ignore rule",
		Description: "Apply an ignore rule to the transactions already in the ledger. Transactions whose ignored state the person set by hand are left alone.",
		Annotations: overwriting(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in ApplyIgnoreRuleInput) (*sdk.CallToolResult, ApplyIgnoreRuleOutput, error) {
		access, err := requireScope(req, connector.ScopeWrite)
		if err != nil {
			return nil, ApplyIgnoreRuleOutput{}, err
		}
		ruleID, err := uuid.Parse(strings.TrimSpace(in.RuleID))
		if err != nil {
			return nil, ApplyIgnoreRuleOutput{}, errors.New("rule_id must be a valid UUID")
		}
		ignored, err := deps.CashflowCommands.ApplyIgnoreRuleToExisting(ctx, access.AccountID, ruleID)
		if err != nil {
			if errors.Is(err, cashflow.ErrIgnoreRuleNotFound) {
				return nil, ApplyIgnoreRuleOutput{}, cashflow.ErrIgnoreRuleNotFound
			}
			return nil, ApplyIgnoreRuleOutput{}, failure(ctx, log, "apply_ignore_rule", err)
		}
		return nil, ApplyIgnoreRuleOutput{Ignored: ignored}, nil
	})
}

// taggedBy attributes a tag to the connected client behind the access token.
func taggedBy(access *connector.Access) cashflow.TagSetter {
	return cashflow.TaggedByConnector(access.ClientID, access.ClientName)
}
