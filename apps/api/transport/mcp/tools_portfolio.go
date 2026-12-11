package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/date"
	"github.com/lennardclaproth/ta11y/internal/logging"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/portfolio"
)

// PortfolioPeriodInput narrows portfolio figures to a date range.
type PortfolioPeriodInput struct {
	From string `json:"from,omitempty" jsonschema:"First date, YYYY-MM-DD, inclusive; default the start of the portfolio"`
	To   string `json:"to,omitempty" jsonschema:"Last date, YYYY-MM-DD, inclusive; default today"`
}

func (p PortfolioPeriodInput) parse() (*time.Time, *time.Time, error) {
	return date.ParseFromTo(p.From, p.To)
}

// PortfolioOverviewOutput is the portfolio over a period.
type PortfolioOverviewOutput struct {
	HasData               bool    `json:"has_data" jsonschema:"False when the portfolio has no daily figures in the period; the other figures are then empty"`
	From                  string  `json:"from,omitempty" jsonschema:"First day the figures cover, YYYY-MM-DD"`
	To                    string  `json:"to,omitempty" jsonschema:"Last day the figures cover, YYYY-MM-DD"`
	MarketValue           string  `json:"market_value,omitempty" jsonschema:"Value on the last day"`
	PaidIn                string  `json:"paid_in,omitempty" jsonschema:"Money put in by the last day: value less profit"`
	CostBasis             string  `json:"cost_basis,omitempty" jsonschema:"Cost of the open positions on the last day"`
	TotalPnL              string  `json:"total_pnl,omitempty" jsonschema:"Profit or loss since the start, by the last day: price gains, realized results and dividends, less costs"`
	TotalPnLPct           float64 `json:"total_pnl_pct" jsonschema:"total_pnl over cost_basis, in percent"`
	PaidInChange          string  `json:"paid_in_change,omitempty" jsonschema:"Money put in (positive) or taken out (negative) within the period"`
	PeriodPnL             string  `json:"period_pnl,omitempty" jsonschema:"Profit or loss made within the period"`
	Dividends             string  `json:"dividends,omitempty" jsonschema:"Dividends received within the period"`
	Costs                 string  `json:"costs,omitempty" jsonschema:"Fees and taxes paid within the period"`
	TimeWeightedReturnPct float64 `json:"time_weighted_return_pct" jsonschema:"Time-weighted return over the period, in percent: money put in or taken out does not count"`
	UnlinkedPositions     int     `json:"unlinked_positions" jsonschema:"Open positions, today, that match no listing; they are left out of every figure above whatever the period"`
	UnlinkedCostBasis     string  `json:"unlinked_cost_basis" jsonschema:"Cost basis of those unlinked positions, today"`
	UnpricedPositions     int     `json:"unpriced_positions" jsonschema:"Open positions, today, that are linked but have no daily figures yet (opened today, or their listing has no symbol); also left out of every figure above"`
	UnpricedCostBasis     string  `json:"unpriced_cost_basis" jsonschema:"Cost basis of those unpriced positions, today"`
}

// ListPositionsInput selects positions.
type ListPositionsInput struct {
	IncludeClosed bool `json:"include_closed,omitempty" jsonschema:"Also return closed positions"`
}

// Position is one portfolio position as tools return it.
type Position struct {
	ID          string   `json:"id" jsonschema:"Pass to get_position_return"`
	Symbol      *string  `json:"symbol"`
	Name        *string  `json:"name"`
	ISIN        *string  `json:"isin" jsonschema:"The listing's ISIN, or the position's own when it is unlinked"`
	Type        *string  `json:"type" jsonschema:"The listing's instrument type, such as Common Stock or ETF"`
	Exchange    *string  `json:"exchange"`
	Currency    *string  `json:"currency" jsonschema:"The listing's trading currency; amounts are not converted"`
	Unlinked    bool     `json:"unlinked" jsonschema:"No listing matches this position, so it has no price: only its cost basis counts, and it has no market value or return"`
	Unpriced    bool     `json:"unpriced" jsonschema:"Linked, but no daily figures yet (opened today, or its listing has no symbol): like unlinked, only its cost basis counts"`
	Closed      bool     `json:"closed"`
	OpenDate    string   `json:"open_date" jsonschema:"YYYY-MM-DD"`
	CloseDate   *string  `json:"close_date" jsonschema:"YYYY-MM-DD, null while open"`
	Quantity    float64  `json:"quantity"`
	CostBasis   string   `json:"cost_basis"`
	MarketValue *string  `json:"market_value" jsonschema:"Null when unlinked or unpriced"`
	PricedOn    *string  `json:"priced_on" jsonschema:"Day of the latest price, YYYY-MM-DD"`
	WeightPct   *float64 `json:"weight_pct" jsonschema:"Share of the open positions' market value, in percent; null when closed or unpriced"`
	TotalPnL    *string  `json:"total_pnl" jsonschema:"Profit or loss: price gains, realized results and dividends, less costs"`
	TotalPnLPct *float64 `json:"total_pnl_pct" jsonschema:"total_pnl over cost basis, in percent"`
	RealizedPnL string   `json:"realized_pnl"`
	Dividends   string   `json:"dividends"`
	Costs       string   `json:"costs" jsonschema:"Fees and taxes"`
}

// ListPositionsOutput lists positions.
type ListPositionsOutput struct {
	Positions []Position `json:"positions"`
}

// PositionReturnInput selects one position and a period.
type PositionReturnInput struct {
	PositionID string `json:"position_id" jsonschema:"The id list_positions returns"`
	PortfolioPeriodInput
}

// PositionReturnOutput is one position's result over a period.
type PositionReturnOutput struct {
	Position              Position `json:"position"`
	HasData               bool     `json:"has_data" jsonschema:"False when the position has no daily figures in the period (always when unlinked); the period figures are then empty"`
	From                  string   `json:"from,omitempty" jsonschema:"First day the figures cover, YYYY-MM-DD"`
	To                    string   `json:"to,omitempty" jsonschema:"Last day the figures cover, YYYY-MM-DD"`
	Quantity              float64  `json:"quantity"`
	StartValue            string   `json:"start_value,omitempty" jsonschema:"Value on the day before the period"`
	MarketValue           string   `json:"market_value,omitempty" jsonschema:"Value on the last day"`
	CostBasis             string   `json:"cost_basis,omitempty" jsonschema:"Cost basis on the last day"`
	TotalPnL              string   `json:"total_pnl,omitempty" jsonschema:"Profit or loss since the position opened, by the last day"`
	TotalPnLPct           float64  `json:"total_pnl_pct" jsonschema:"total_pnl over cost basis, in percent"`
	PeriodPnL             string   `json:"period_pnl,omitempty" jsonschema:"Profit or loss made within the period"`
	Dividends             string   `json:"dividends,omitempty" jsonschema:"Dividends received within the period"`
	Costs                 string   `json:"costs,omitempty" jsonschema:"Fees and taxes paid within the period"`
	TimeWeightedReturnPct float64  `json:"time_weighted_return_pct" jsonschema:"Time-weighted return over the period, in percent: buying or selling does not count"`
}

// PortfolioDevelopmentInput selects the series.
type PortfolioDevelopmentInput struct {
	PortfolioPeriodInput
	Interval string `json:"interval,omitempty" jsonschema:"day (default), week or month: one point per interval, its last day. Use month for periods longer than a few months"`
}

// DevelopmentPoint is one point of the portfolio series.
type DevelopmentPoint struct {
	Date                  string  `json:"date" jsonschema:"YYYY-MM-DD"`
	MarketValue           string  `json:"market_value"`
	PaidIn                string  `json:"paid_in" jsonschema:"Money put in by this day"`
	TotalPnL              string  `json:"total_pnl"`
	TimeWeightedReturnPct float64 `json:"time_weighted_return_pct" jsonschema:"Time-weighted return from the start of the period to this day, in percent"`
}

// PortfolioDevelopmentOutput is the portfolio series.
type PortfolioDevelopmentOutput struct {
	Interval string             `json:"interval"`
	Points   []DevelopmentPoint `json:"points"`
}

// SearchPortfolioTransactionsInput searches and pages through portfolio transactions.
type SearchPortfolioTransactionsInput struct {
	Query     string `json:"query,omitempty" jsonschema:"Case-insensitive text matched against description, source, symbol and ISIN"`
	Type      string `json:"type,omitempty" jsonschema:"BUY, SELL, DIVIDEND, TAX, FEE or CASH"`
	Origin    string `json:"origin,omitempty" jsonschema:"IMPORT (from a broker file) or MANUAL (entered in ta11y)"`
	Source    string `json:"source,omitempty" jsonschema:"Case-insensitive text the source (broker) must contain"`
	Listing   string `json:"listing,omitempty" jsonschema:"Case-insensitive text the symbol or ISIN must contain"`
	From      string `json:"from,omitempty" jsonschema:"First date, YYYY-MM-DD, inclusive"`
	To        string `json:"to,omitempty" jsonschema:"Last date, YYYY-MM-DD, inclusive"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Page size, 1-200; default 50"`
	Offset    int    `json:"offset,omitempty" jsonschema:"How many matching transactions to skip"`
	SortOrder string `json:"sort_order,omitempty" jsonschema:"By date: desc (default) or asc"`
}

// PortfolioTransaction is one portfolio transaction as tools return it.
type PortfolioTransaction struct {
	ID          string  `json:"id"`
	Date        string  `json:"date" jsonschema:"YYYY-MM-DD"`
	Type        string  `json:"type"`
	Origin      string  `json:"origin"`
	Source      string  `json:"source"`
	Symbol      *string `json:"symbol"`
	ISIN        *string `json:"isin"`
	Description string  `json:"description"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   string  `json:"unit_price"`
	Amount      string  `json:"amount" jsonschema:"Positive, except a CASH withdrawal"`
}

// SearchPortfolioTransactionsOutput is one page of matching portfolio transactions.
type SearchPortfolioTransactionsOutput struct {
	Total        int                    `json:"total" jsonschema:"How many transactions match in all"`
	Offset       int                    `json:"offset"`
	Limit        int                    `json:"limit"`
	Transactions []PortfolioTransaction `json:"transactions"`
}

func registerPortfolioTools(server *sdk.Server, log logging.Logger, deps Deps) {
	sdk.AddTool(server, &sdk.Tool{
		Name:  "get_portfolio_overview",
		Title: "Portfolio overview",
		Description: "The investment portfolio over a period: value, money paid in, cost basis and profit or loss at the end, " +
			"and the profit, dividends, costs and time-weighted return within it. Positions without a price (unlinked or unpriced) are left out and counted separately, as they are today.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in PortfolioPeriodInput) (*sdk.CallToolResult, PortfolioOverviewOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, PortfolioOverviewOutput{}, err
		}
		from, to, err := in.parse()
		if err != nil {
			return nil, PortfolioOverviewOutput{}, err
		}
		overview, err := deps.PortfolioQueries.Overview(ctx, access.AccountID, from, to)
		if err != nil {
			return nil, PortfolioOverviewOutput{}, failure(ctx, log, "get_portfolio_overview", err)
		}
		return nil, toPortfolioOverview(overview), nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "list_positions",
		Title: "List positions",
		Description: "The portfolio's open positions (and closed ones with include_closed) with quantity, cost basis, market value, weight, " +
			"profit or loss, dividends and costs, and the listing's ISIN, type, exchange and currency. Unlinked and unpriced positions have a cost basis but no price, value or return.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in ListPositionsInput) (*sdk.CallToolResult, ListPositionsOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, ListPositionsOutput{}, err
		}
		positions, err := deps.PortfolioQueries.PositionsForAccount(ctx, access.AccountID, in.IncludeClosed)
		if err != nil {
			return nil, ListPositionsOutput{}, failure(ctx, log, "list_positions", err)
		}
		weights := portfolio.PositionWeightsPct(positions)
		out := ListPositionsOutput{Positions: make([]Position, 0, len(positions))}
		for _, position := range positions {
			out.Positions = append(out.Positions, toPosition(position, weights))
		}
		return nil, out, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "get_position_return",
		Title: "Position return",
		Description: "One position's value, profit or loss, dividends, costs and time-weighted return over a period, from its daily figures. " +
			"Get the position_id from list_positions.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in PositionReturnInput) (*sdk.CallToolResult, PositionReturnOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, PositionReturnOutput{}, err
		}
		positionID, err := uuid.Parse(strings.TrimSpace(in.PositionID))
		if err != nil {
			return nil, PositionReturnOutput{}, errors.New("position_id must be an id from list_positions")
		}
		from, to, err := in.parse()
		if err != nil {
			return nil, PositionReturnOutput{}, err
		}
		result, err := deps.PortfolioQueries.PositionReturn(ctx, access.AccountID, positionID, from, to)
		if errors.Is(err, portfolio.ErrPositionNotFound) {
			return nil, PositionReturnOutput{}, errors.New("no position with this id; list_positions (with include_closed) gives the ids")
		}
		if err != nil {
			return nil, PositionReturnOutput{}, failure(ctx, log, "get_position_return", err)
		}
		return nil, toPositionReturn(result), nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "get_portfolio_development",
		Title: "Portfolio development",
		Description: "The portfolio's value, money paid in, profit or loss and time-weighted return over time, one point per day, week or month. " +
			"Positions without a price are left out. At most 1000 points: a longer daily series is refused, so ask for week or month, or a shorter period.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in PortfolioDevelopmentInput) (*sdk.CallToolResult, PortfolioDevelopmentOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, PortfolioDevelopmentOutput{}, err
		}
		interval, err := parseInterval(in.Interval)
		if err != nil {
			return nil, PortfolioDevelopmentOutput{}, err
		}
		from, to, err := in.parse()
		if err != nil {
			return nil, PortfolioDevelopmentOutput{}, err
		}
		points, err := deps.PortfolioQueries.Development(ctx, access.AccountID, from, to)
		if err != nil {
			return nil, PortfolioDevelopmentOutput{}, failure(ctx, log, "get_portfolio_development", err)
		}
		out := PortfolioDevelopmentOutput{Interval: interval, Points: toDevelopmentPoints(points, interval)}
		if len(out.Points) > maxDevelopmentPoints {
			return nil, PortfolioDevelopmentOutput{}, fmt.Errorf("%d points is more than %d; use a wider interval (week or month) or a shorter period", len(out.Points), maxDevelopmentPoints)
		}
		return nil, out, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:  "search_portfolio_transactions",
		Title: "Search portfolio transactions",
		Description: "Search and page through the portfolio's transactions (buys, sells, dividends, taxes, fees, cash), newest first by default. " +
			"Returns the total match count, so page with offset until it is covered.",
		Annotations: readOnly(),
	}, func(ctx context.Context, req *sdk.CallToolRequest, in SearchPortfolioTransactionsInput) (*sdk.CallToolResult, SearchPortfolioTransactionsOutput, error) {
		access, err := requireScope(req, connector.ScopeRead)
		if err != nil {
			return nil, SearchPortfolioTransactionsOutput{}, err
		}
		query, err := in.toQuery(access.AccountID)
		if err != nil {
			return nil, SearchPortfolioTransactionsOutput{}, err
		}
		result, err := deps.PortfolioQueries.Transactions(ctx, query)
		if err != nil {
			return nil, SearchPortfolioTransactionsOutput{}, failure(ctx, log, "search_portfolio_transactions", err)
		}
		out := SearchPortfolioTransactionsOutput{
			Total:        result.Total,
			Offset:       query.Offset,
			Limit:        query.Limit,
			Transactions: make([]PortfolioTransaction, 0, len(result.Transactions)),
		}
		for _, tx := range result.Transactions {
			out.Transactions = append(out.Transactions, toPortfolioTransaction(tx))
		}
		return nil, out, nil
	})
}

// toQuery validates the search and maps it to the feature's query for accountID.
func (in SearchPortfolioTransactionsInput) toQuery(accountID uuid.UUID) (portfolio.TransactionListQuery, error) {
	for name, value := range map[string]string{"query": in.Query, "source": in.Source, "listing": in.Listing} {
		if utf8.RuneCountInString(value) > maxSearchTextLength {
			return portfolio.TransactionListQuery{}, fmt.Errorf("%s is longer than %d characters", name, maxSearchTextLength)
		}
	}
	var txType *portfolio.TransactionType
	if raw := strings.ToUpper(strings.TrimSpace(in.Type)); raw != "" {
		switch typed := portfolio.TransactionType(raw); typed {
		case portfolio.TxBuy, portfolio.TxSell, portfolio.TxDividend, portfolio.TxTax, portfolio.TxFee, portfolio.TxCash:
			txType = &typed
		default:
			return portfolio.TransactionListQuery{}, errors.New("type must be one of: BUY, SELL, DIVIDEND, TAX, FEE, CASH")
		}
	}
	var origin *portfolio.TransactionOrigin
	if raw := strings.ToUpper(strings.TrimSpace(in.Origin)); raw != "" {
		switch typed := portfolio.TransactionOrigin(raw); typed {
		case portfolio.TransactionOriginImport, portfolio.TransactionOriginManual:
			origin = &typed
		default:
			return portfolio.TransactionListQuery{}, errors.New("origin must be IMPORT or MANUAL")
		}
	}
	sortOrder := strings.ToLower(strings.TrimSpace(in.SortOrder))
	if sortOrder != "" && sortOrder != string(portfolio.TransactionSortOrderAsc) && sortOrder != string(portfolio.TransactionSortOrderDesc) {
		return portfolio.TransactionListQuery{}, errors.New("sort_order must be asc or desc")
	}
	from, to, err := date.ParseFromTo(in.From, in.To)
	if err != nil {
		return portfolio.TransactionListQuery{}, err
	}
	if to != nil {
		end := date.EndOfDayUTC(*to)
		to = &end
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	return portfolio.TransactionListQuery{
		AccountID: accountID,
		From:      from,
		To:        to,
		Limit:     min(limit, maxPageSize),
		Offset:    max(in.Offset, 0),
		SortBy:    portfolio.TransactionSortByDate,
		SortOrder: portfolio.NormalizeTransactionSortOrder(sortOrder),
		Q:         strings.TrimSpace(in.Query),
		Type:      txType,
		Origin:    origin,
		Source:    strings.TrimSpace(in.Source),
		Listing:   strings.TrimSpace(in.Listing),
	}, nil
}

const (
	// maxDevelopmentPoints bounds one development answer.
	maxDevelopmentPoints = 1000
	// maxSearchTextLength bounds a text filter of the transaction search.
	maxSearchTextLength = 200
)

const (
	intervalDay   = "day"
	intervalWeek  = "week"
	intervalMonth = "month"
)

func parseInterval(raw string) (string, error) {
	switch interval := strings.ToLower(strings.TrimSpace(raw)); interval {
	case "":
		return intervalDay, nil
	case intervalDay, intervalWeek, intervalMonth:
		return interval, nil
	default:
		return "", fmt.Errorf("interval must be %s, %s or %s", intervalDay, intervalWeek, intervalMonth)
	}
}

// toDevelopmentPoints keeps the last point of each interval; the chained return of that
// point already covers the days dropped before it.
func toDevelopmentPoints(points []portfolio.DevelopmentPoint, interval string) []DevelopmentPoint {
	bucket := func(day time.Time) string {
		switch interval {
		case intervalWeek:
			year, week := day.ISOWeek()
			return fmt.Sprintf("%d-%d", year, week)
		case intervalMonth:
			return day.Format("2006-01")
		default:
			return day.Format(time.DateOnly)
		}
	}
	out := make([]DevelopmentPoint, 0, len(points))
	for i, point := range points {
		if i+1 < len(points) && bucket(points[i+1].Date) == bucket(point.Date) {
			continue
		}
		out = append(out, DevelopmentPoint{
			Date:                  point.Date.Format(time.DateOnly),
			MarketValue:           formatAmount(point.MarketValue),
			PaidIn:                formatAmount(point.PaidIn),
			TotalPnL:              formatAmount(point.TotalPnL),
			TimeWeightedReturnPct: roundPct(point.TimeWeightedReturnPct),
		})
	}
	return out
}

func toPortfolioOverview(overview *portfolio.Overview) PortfolioOverviewOutput {
	out := PortfolioOverviewOutput{
		UnlinkedPositions: overview.UnlinkedPositions,
		UnlinkedCostBasis: formatAmount(overview.UnlinkedCostBasis),
		UnpricedPositions: overview.UnpricedPositions,
		UnpricedCostBasis: formatAmount(overview.UnpricedCostBasis),
	}
	period := overview.Period
	if period == nil {
		return out
	}
	out.HasData = true
	out.From = period.From.Format(time.DateOnly)
	out.To = period.To.Format(time.DateOnly)
	out.MarketValue = formatAmount(period.MarketValue)
	out.PaidIn = formatAmount(period.PaidIn)
	out.CostBasis = formatAmount(period.CostBasis)
	out.TotalPnL = formatAmount(period.TotalPnL)
	out.TotalPnLPct = roundPct(period.TotalPnLPct)
	out.PaidInChange = formatAmount(period.PaidInChange)
	out.PeriodPnL = formatAmount(period.PeriodPnL)
	out.Dividends = formatAmount(period.Dividends)
	out.Costs = formatAmount(period.Costs)
	out.TimeWeightedReturnPct = roundPct(period.TimeWeightedReturnPct)
	return out
}

func toPosition(position *portfolio.PositionWithLatestSnapshot, weights map[uuid.UUID]float64) Position {
	out := Position{
		ID:          position.ID.String(),
		Symbol:      position.Symbol,
		Name:        position.Name,
		ISIN:        position.ListingISIN,
		Type:        position.ListingType,
		Exchange:    position.Exchange,
		Unlinked:    position.Unlinked(),
		Unpriced:    position.Unpriced(),
		Closed:      position.IsClosed,
		OpenDate:    position.OpenDate.Format(time.DateOnly),
		Quantity:    position.Quantity,
		CostBasis:   formatAmount(position.CostBasis),
		TotalPnLPct: roundPctPtr(position.TotalPnLPct),
		RealizedPnL: formatAmount(position.RealizedPnL),
		Dividends:   formatAmount(position.Income),
		Costs:       formatAmount(position.Fees + position.Taxes),
	}
	if out.ISIN == nil {
		out.ISIN = position.ISIN
	}
	if position.Currency != nil {
		currency := string(*position.Currency)
		out.Currency = &currency
	}
	if position.CloseDate != nil {
		closeDate := position.CloseDate.Format(time.DateOnly)
		out.CloseDate = &closeDate
	}
	if position.MarketValue != nil {
		value := formatAmount(money.Price(*position.MarketValue))
		out.MarketValue = &value
	}
	if position.LastSnapshotAt != nil {
		pricedOn := position.LastSnapshotAt.Format(time.DateOnly)
		out.PricedOn = &pricedOn
	}
	if weight, ok := weights[position.ID]; ok {
		weight = roundPct(weight)
		out.WeightPct = &weight
	}
	if position.TotalPnL != nil {
		pnl := formatAmount(money.Price(*position.TotalPnL))
		out.TotalPnL = &pnl
	}
	return out
}

func toPositionReturn(result *portfolio.PositionReturn) PositionReturnOutput {
	out := PositionReturnOutput{Position: toPosition(result.Position, nil)}
	period := result.Period
	if period == nil {
		return out
	}
	out.HasData = true
	out.From = period.From.Format(time.DateOnly)
	out.To = period.To.Format(time.DateOnly)
	out.Quantity = period.Quantity
	out.StartValue = formatAmount(period.StartValue)
	out.MarketValue = formatAmount(period.MarketValue)
	out.CostBasis = formatAmount(period.CostBasis)
	out.TotalPnL = formatAmount(period.TotalPnL)
	out.TotalPnLPct = roundPct(period.TotalPnLPct)
	out.PeriodPnL = formatAmount(period.PeriodPnL)
	out.Dividends = formatAmount(period.Dividends)
	out.Costs = formatAmount(period.Costs)
	out.TimeWeightedReturnPct = roundPct(period.TimeWeightedReturnPct)
	return out
}

func toPortfolioTransaction(tx portfolio.TransactionWithListingID) PortfolioTransaction {
	symbol := tx.Symbol
	if symbol == nil || strings.TrimSpace(*symbol) == "" {
		symbol = tx.ListingSymbol
	}
	return PortfolioTransaction{
		ID:          tx.ID.String(),
		Date:        tx.OccurredAt.Format(time.DateOnly),
		Type:        string(tx.Type),
		Origin:      string(tx.Origin),
		Source:      tx.Source,
		Symbol:      symbol,
		ISIN:        tx.ISIN,
		Description: tx.Description,
		Quantity:    tx.Quantity,
		UnitPrice:   formatAmount(tx.UnitPrice),
		Amount:      formatAmount(portfolio.SignedAmount(tx.Transaction)),
	}
}

// roundPct keeps two decimals of a percentage.
func roundPct(pct float64) float64 {
	return math.Round(pct*100) / 100
}

func roundPctPtr(pct *float64) *float64 {
	if pct == nil {
		return nil
	}
	rounded := roundPct(*pct)
	return &rounded
}
