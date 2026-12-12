package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/date"
	"github.com/lennardclaproth/ta11y/internal/logging"
	"github.com/lennardclaproth/ta11y/internal/money"
)

const (
	defaultPageSize = 50
	maxPageSize     = 200
)

// SearchTransactionsInput searches and pages through transactions.
type SearchTransactionsInput struct {
	TransactionFilter
	Limit     int    `json:"limit,omitempty" jsonschema:"Page size, 1-200; default 50"`
	Offset    int    `json:"offset,omitempty" jsonschema:"How many matching transactions to skip"`
	SortBy    string `json:"sort_by,omitempty" jsonschema:"date (default), description, note, tag, source or amount"`
	SortOrder string `json:"sort_order,omitempty" jsonschema:"desc (default) or asc"`
}

// SearchTransactionsOutput is one page of matching transactions.
type SearchTransactionsOutput struct {
	Total        int           `json:"total" jsonschema:"How many transactions match in all"`
	Offset       int           `json:"offset"`
	Limit        int           `json:"limit"`
	Transactions []Transaction `json:"transactions"`
}

// TagUsage is one tag and how many transactions carry it.
type TagUsage struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ListTagsOutput is the account's tag vocabulary.
type ListTagsOutput struct {
	Tags []TagUsage `json:"tags" jsonschema:"Every tag in use, most used first"`
}

// PeriodInput narrows analytics to a date range.
type PeriodInput struct {
	From           string `json:"from,omitempty" jsonschema:"First date, YYYY-MM-DD, inclusive"`
	To             string `json:"to,omitempty" jsonschema:"Last date, YYYY-MM-DD, inclusive"`
	IncludeIgnored bool   `json:"include_ignored,omitempty" jsonschema:"Count ignored transactions too"`
}

func (p PeriodInput) toFilter(access *connector.Access) (cashflow.AnalyticsFilter, error) {
	from, to, err := date.ParseFromTo(p.From, p.To)
	if err != nil {
		return cashflow.AnalyticsFilter{}, err
	}
	return cashflow.AnalyticsFilter{AccountID: access.AccountID, From: from, To: to, IncludeIgnored: p.IncludeIgnored}, nil
}

// TagTotal is the total amount carried by one tag.
type TagTotal struct {
	Tag   string `json:"tag" jsonschema:"untagged for transactions without a tag"`
	Total string `json:"total" jsonschema:"Euro"`
}

// TagDistributionOutput is the amount per tag, split by direction.
type TagDistributionOutput struct {
	Combined []TagTotal `json:"combined"`
	Incoming []TagTotal `json:"incoming"`
	Outgoing []TagTotal `json:"outgoing"`
}

// MonthTotals is one month's cashflow.
type MonthTotals struct {
	Month    string `json:"month" jsonschema:"YYYY-MM"`
	Incoming string `json:"incoming" jsonschema:"Euro"`
	Outgoing string `json:"outgoing" jsonschema:"Euro"`
	Net      string `json:"net" jsonschema:"Euro, incoming minus outgoing"`
}

// MonthlyCashflowOutput is cashflow per month.
type MonthlyCashflowOutput struct {
	Months []MonthTotals `json:"months"`
}

// IgnoreRule is one ignore rule.
type IgnoreRule struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MatchField   string `json:"match_field" jsonschema:"description or note"`
	Contains     string `json:"contains"`
	Direction    string `json:"direction" jsonschema:"in, out, or empty for both"`
	Source       string `json:"source" jsonschema:"The bank it is limited to, empty for all"`
	Enabled      bool   `json:"enabled"`
	IgnoredTotal int    `json:"ignored_total" jsonschema:"How many transactions it has ignored"`
}

// ListIgnoreRulesOutput lists the account's ignore rules.
type ListIgnoreRulesOutput struct {
	Rules []IgnoreRule `json:"rules"`
}

// NoInput is the input of tools that take no arguments.
type NoInput struct{}

func readOnly() *sdk.ToolAnnotations {
	return &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)}
}

func boolPtr(v bool) *bool { return &v }

func registerReadTools(server *sdk.Server, log logging.Logger, deps Deps) {
	sdk.AddTool(server, &sdk.Tool{
		Name:  "search_transactions",
		Title: "Search transactions",
		Description: "Search and page through the person's cashflow transactions, newest first by default. " +
			"Use untagged=true to find what still needs a tag. Returns the total match count, so page with offset until it is covered.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in SearchTransactionsInput) (*sdk.CallToolResult, SearchTransactionsOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, SearchTransactionsOutput{}, err
		}
		filters, err := in.toFilters(access.AccountID)
		if err != nil {
			return nil, SearchTransactionsOutput{}, err
		}
		sort, err := cashflow.ParseTransactionSort(in.SortBy, in.SortOrder)
		if err != nil {
			return nil, SearchTransactionsOutput{}, err
		}
		limit := in.Limit
		if limit <= 0 {
			limit = defaultPageSize
		}
		limit = min(limit, maxPageSize)
		offset := max(in.Offset, 0)

		result, err := deps.CashflowQueries.ListTransactions(ctx, cashflow.TransactionListQuery{
			AccountID:   access.AccountID,
			Limit:       limit,
			Offset:      offset,
			Sort:        sort,
			Q:           filters.Query,
			Description: filters.Description,
			Note:        filters.Note,
			Source:      filters.Source,
			Direction:   filters.Direction,
			Tags:        filters.Tags,
			Untagged:    *filters.Untagged,
			TagSource:   filters.TagSource,
			HideIgnored: *filters.HideIgnored,
			ImportID:    filters.ImportID,
			Purposes:    filters.Purposes,
			From:        filters.From,
			To:          filters.To,
		})
		if err != nil {
			return nil, SearchTransactionsOutput{}, failure(ctx, log, "search_transactions", err)
		}
		out := SearchTransactionsOutput{Total: result.Total, Offset: offset, Limit: limit, Transactions: make([]Transaction, 0, len(result.Transactions))}
		for _, tx := range result.Transactions {
			out.Transactions = append(out.Transactions, toTransaction(tx))
		}
		return nil, out, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "list_tags",
		Title: "List tags",
		Description: "List every tag the person uses, with how many transactions carry it, most used first. " +
			"Call this before tagging and reuse these tags; only invent a new one when none fits.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, _ NoInput) (*sdk.CallToolResult, ListTagsOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, ListTagsOutput{}, err
		}
		tags, err := deps.CashflowQueries.Tags(ctx, access.AccountID)
		if err != nil {
			return nil, ListTagsOutput{}, failure(ctx, log, "list_tags", err)
		}
		out := ListTagsOutput{Tags: make([]TagUsage, 0, len(tags))}
		for _, tag := range tags {
			out.Tags = append(out.Tags, TagUsage{Tag: tag.Tag, Count: tag.Count})
		}
		return nil, out, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "get_tag_distribution",
		Title:       "Amount per tag",
		Description: "Total amount per tag over a period, combined and split into incoming and outgoing. Ignored transactions are left out unless include_ignored is set.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in PeriodInput) (*sdk.CallToolResult, TagDistributionOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, TagDistributionOutput{}, err
		}
		filter, err := in.toFilter(access)
		if err != nil {
			return nil, TagDistributionOutput{}, err
		}
		dist, err := deps.CashflowQueries.TagDistribution(ctx, filter)
		if err != nil {
			return nil, TagDistributionOutput{}, failure(ctx, log, "get_tag_distribution", err)
		}
		return nil, TagDistributionOutput{
			Combined: toTagTotals(dist.Combined),
			Incoming: toTagTotals(dist.Incoming),
			Outgoing: toTagTotals(dist.Outgoing),
		}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "get_monthly_cashflow",
		Title:       "Monthly cashflow",
		Description: "Incoming, outgoing and net amount per calendar month over a period. Ignored transactions are left out unless include_ignored is set.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in PeriodInput) (*sdk.CallToolResult, MonthlyCashflowOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, MonthlyCashflowOutput{}, err
		}
		filter, err := in.toFilter(access)
		if err != nil {
			return nil, MonthlyCashflowOutput{}, err
		}
		points, err := deps.CashflowQueries.MonthlyAnalytics(ctx, filter)
		if err != nil {
			return nil, MonthlyCashflowOutput{}, failure(ctx, log, "get_monthly_cashflow", err)
		}
		out := MonthlyCashflowOutput{Months: make([]MonthTotals, 0, len(points))}
		for _, point := range points {
			out.Months = append(out.Months, MonthTotals{
				Month:    point.Month.Format("2006-01"),
				Incoming: formatAmount(money.Price(point.IncomingCents)),
				Outgoing: formatAmount(money.Price(point.OutgoingCents)),
				Net:      formatSigned(point.NetCents),
			})
		}
		return nil, out, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_ignore_rules",
		Title:       "List ignore rules",
		Description: "List the person's ignore rules: text in a description or note that marks transactions (such as transfers between their own accounts) as ignored for the cashflow totals.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, _ NoInput) (*sdk.CallToolResult, ListIgnoreRulesOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, ListIgnoreRulesOutput{}, err
		}
		rules, err := deps.CashflowQueries.IgnoreRules(ctx, access.AccountID)
		if err != nil {
			return nil, ListIgnoreRulesOutput{}, failure(ctx, log, "list_ignore_rules", err)
		}
		out := ListIgnoreRulesOutput{Rules: make([]IgnoreRule, 0, len(rules))}
		for _, rule := range rules {
			out.Rules = append(out.Rules, toIgnoreRule(rule))
		}
		return nil, out, nil
	})
}

func toTagTotals(entries []cashflow.TagDistributionEntry) []TagTotal {
	out := make([]TagTotal, 0, len(entries))
	for _, entry := range entries {
		out = append(out, TagTotal{Tag: entry.Tag, Total: formatAmount(money.Price(entry.TotalCents))})
	}
	return out
}

// formatSigned renders a net amount that may be negative.
func formatSigned(scaled int64) string {
	if scaled < 0 {
		return "-" + formatAmount(money.Price(-scaled))
	}
	return formatAmount(money.Price(scaled))
}

func toIgnoreRule(rule *cashflow.IgnoreRule) IgnoreRule {
	direction := ""
	if rule.Direction != nil {
		direction = string(*rule.Direction)
	}
	return IgnoreRule{
		ID:           rule.ID.String(),
		Name:         rule.Name,
		MatchField:   string(rule.MatchField),
		Contains:     rule.Contains,
		Direction:    direction,
		Source:       rule.Source,
		Enabled:      rule.Enabled,
		IgnoredTotal: rule.IgnoredTotal,
	}
}
