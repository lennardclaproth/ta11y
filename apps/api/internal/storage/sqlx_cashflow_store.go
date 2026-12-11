package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
)

// SQLXCashflowStore persists and reads cashflow transactions, including the
// analytics read models. It satisfies the cashflow command and query contracts.
type SQLXCashflowStore struct {
	db            *DB
	tableName     string
	accountsTable string
}

var (
	_ cashflow.CommandStore = (*SQLXCashflowStore)(nil)
	_ cashflow.QueryStore   = (*SQLXCashflowStore)(nil)
)

// NewSQLXCashflowStore creates a cashflow transaction store backed by SQLX.
func NewSQLXCashflowStore(db *DB) *SQLXCashflowStore {
	return &SQLXCashflowStore{
		db:            db,
		tableName:     qualifyTable(SchemaCashflow, TableTransactions),
		accountsTable: qualifyTable(SchemaCashflow, TableAccounts),
	}
}

// CreateAccount inserts the cashflow account projection, ignoring an existing row.
func (s *SQLXCashflowStore) CreateAccount(ctx context.Context, acc *cashflow.Account) error {
	query := fmt.Sprintf(`
		INSERT INTO %s (id, account_id, created_at, updated_at)
		VALUES (:id, :account_id, :created_at, :updated_at)
		ON CONFLICT (account_id) DO NOTHING
	`, s.accountsTable)
	_, err := sqlx.NamedExecContext(ctx, s.db.GetExecutor(ctx), query, acc)
	return err
}

// CreateTransactions persists a batch of cashflow transactions in a single insert,
// skipping rows whose checksum already exists, and returns the number inserted.
func (s *SQLXCashflowStore) CreateTransactions(ctx context.Context, txs []*cashflow.Transaction) (int, error) {
	if len(txs) == 0 {
		return 0, nil
	}
	query := fmt.Sprintf(`
		INSERT INTO %s (
			id, account_id, description, note, source, amount_cents,
			direction, date, checksum, created_at, updated_at, tag,
			purpose, row_number, ignored, import_id, account_type
		) VALUES (
			:id, :account_id, :description, :note, :source, :amount_cents,
			:direction, :date, :checksum, :created_at, :updated_at, :tag,
			:purpose, :row_number, :ignored, :import_id, :account_type
		)
		ON CONFLICT (checksum) DO NOTHING
	`, s.tableName)
	res, err := sqlx.NamedExecContext(ctx, s.db.GetExecutor(ctx), query, txs)
	if err != nil {
		return 0, fmt.Errorf("cashflow store: bulk insert transactions: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("cashflow store: rows affected: %w", err)
	}
	return int(affected), nil
}

// ListTransactions returns a filtered, sorted, paginated page of cashflow transactions
// with the total match count.
func (s *SQLXCashflowStore) ListTransactions(ctx context.Context, query cashflow.TransactionListQuery) (*cashflow.TransactionListResult, error) {
	q := cashflowQueryFromList(query)
	limit := q.Limit
	if limit == 0 {
		limit = 100
	}

	whereClause, args := buildCashflowWhereClause(q)
	executor := s.db.GetExecutor(ctx)

	totalQuery := s.db.Rebind(fmt.Sprintf("SELECT COUNT(1) FROM %s%s", s.tableName, whereClause))
	total := 0
	if err := sqlx.GetContext(ctx, executor, &total, totalQuery, args...); err != nil {
		return nil, fmt.Errorf("cashflow store: count transactions: %w", err)
	}

	dataQuery := s.db.Rebind(fmt.Sprintf(`
		SELECT * FROM %s
		%s
		ORDER BY %s %s
		LIMIT ?
		OFFSET ?
	`, s.tableName, whereClause, normalizeCashflowSortBy(q.SortBy), normalizeSortOrder(q.SortOrder)))
	dataArgs := append(append([]any{}, args...), limit, q.Offset)

	rows, err := executor.QueryxContext(ctx, dataQuery, dataArgs...)
	if err != nil {
		return nil, fmt.Errorf("cashflow store: fetch transactions: %w", err)
	}
	// Closed explicitly below to report the error; the deferred close covers a panic.
	defer func() { _ = rows.Close() }()
	transactions, err := parseCashflowRows(rows)
	closeErr := rows.Close()
	if err != nil {
		return nil, fmt.Errorf("cashflow store: parse transaction rows: %w", err)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("cashflow store: close transaction rows: %w", closeErr)
	}

	return &cashflow.TransactionListResult{Total: total, Transactions: transactions}, nil
}

// CountByFilter counts cashflow transactions matching application-level filters.
func (s *SQLXCashflowStore) CountByFilter(ctx context.Context, filters cashflow.TransactionFilters) (int, error) {
	whereClause, args := buildCashflowWhereClause(cashflowQueryFromFilters(filters))
	query := s.db.Rebind(fmt.Sprintf("SELECT COUNT(1) FROM %s%s", s.tableName, whereClause))
	total := 0
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &total, query, args...); err != nil {
		return 0, fmt.Errorf("cashflow store: count by filter: %w", err)
	}
	return total, nil
}

// GetTransaction returns one cashflow transaction within an account, or nil when the
// account does not hold a transaction with that id.
func (s *SQLXCashflowStore) GetTransaction(ctx context.Context, accountID, id uuid.UUID) (*cashflow.Transaction, error) {
	query := s.db.Rebind(fmt.Sprintf("SELECT * FROM %s WHERE account_id = ? AND id = ?", s.tableName))
	return s.getTransaction(ctx, query, accountID, id)
}

// GetTransactionByChecksum returns the transaction holding the given dedup checksum
// within an account, or nil when no row holds it.
func (s *SQLXCashflowStore) GetTransactionByChecksum(ctx context.Context, accountID uuid.UUID, checksum string) (*cashflow.Transaction, error) {
	query := s.db.Rebind(fmt.Sprintf("SELECT * FROM %s WHERE account_id = ? AND checksum = ?", s.tableName))
	return s.getTransaction(ctx, query, accountID, checksum)
}

func (s *SQLXCashflowStore) getTransaction(ctx context.Context, query string, args ...any) (*cashflow.Transaction, error) {
	var tx cashflow.Transaction
	if err := sqlx.GetContext(ctx, s.db.GetExecutor(ctx), &tx, query, args...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("cashflow store: fetch transaction: %w", err)
	}
	return &tx, nil
}

// UpdateDate moves one transaction to another date, storing the checksum recomputed for
// it. A checksum already held by another row surfaces as the feature's duplicate error.
func (s *SQLXCashflowStore) UpdateDate(ctx context.Context, accountID, id uuid.UUID, date time.Time, checksum string) (int, error) {
	query := s.db.Rebind(fmt.Sprintf(
		`UPDATE %s SET date = ?, checksum = ?, updated_at = ? WHERE account_id = ? AND id = ?`,
		s.tableName,
	))
	updated, err := s.exec(ctx, query, date, checksum, time.Now().UTC(), accountID, id)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, cashflow.ErrDuplicateTransaction
		}
		return 0, err
	}
	return updated, nil
}

// UpdateTagByIDs sets the tag for the given transaction IDs, records who set it, and
// returns the count updated. The account predicate is what stops a caller mutating
// another account's rows by guessing or replaying transaction ids; rows outside the
// account simply do not match.
func (s *SQLXCashflowStore) UpdateTagByIDs(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID, tag string, setBy cashflow.TagSetter) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	query := fmt.Sprintf(
		`UPDATE %s SET %s, updated_at = ? WHERE account_id = ? AND id IN (?)`,
		s.tableName, tagAssignment,
	)
	args := append(tagAssignmentArgs(tag, setBy), time.Now().UTC(), accountID, ids)
	expanded, args, err := sqlx.In(query, args...)
	if err != nil {
		return 0, fmt.Errorf("cashflow store: expand ids: %w", err)
	}
	return s.exec(ctx, s.db.Rebind(expanded), args...)
}

// tagAssignment writes a tag together with who set it, so the attribution can never
// drift from the tag it describes.
const tagAssignment = `tag = ?, tag_source = ?, tag_source_client_id = ?, tag_source_client_name = ?`

func tagAssignmentArgs(tag string, setBy cashflow.TagSetter) []any {
	source := setBy.Source
	if source == "" {
		source = cashflow.TagSourceUser
	}
	// Unset attribution goes in as an untyped nil: sqlx.In calls driver.Valuer on its
	// arguments, and uuid.UUID's value method panics on a nil *uuid.UUID.
	var clientID, clientName any
	if setBy.ClientID != nil {
		clientID = *setBy.ClientID
	}
	if setBy.ClientName != nil {
		clientName = *setBy.ClientName
	}
	return []any{tag, string(source), clientID, clientName}
}

// UpdateIgnoredByIDs sets the ignored flag for the given transaction IDs and returns
// the count updated. The rows are also marked as decided by hand, which is what keeps
// an ignore rule from undoing the decision on the next import.
func (s *SQLXCashflowStore) UpdateIgnoredByIDs(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID, ignored bool) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	query := fmt.Sprintf(
		`UPDATE %s SET ignored = ?, ignore_overridden = ?, %s updated_at = ? WHERE account_id = ? AND id IN (?)`,
		s.tableName, ignoredByHandAttribution(ignored),
	)
	expanded, args, err := sqlx.In(query, ignored, true, time.Now().UTC(), accountID, ids)
	if err != nil {
		return 0, fmt.Errorf("cashflow store: expand ids: %w", err)
	}
	return s.exec(ctx, s.db.Rebind(expanded), args...)
}

// ignoredByHandAttribution clears the rule a row was ignored by when a person ignores
// it themselves, so the ledger does not keep crediting a rule for a decision it did
// not make. Restoring by hand leaves the attribution in place: the import review has
// to be able to say that the rule caught the row and that it was put back.
func ignoredByHandAttribution(ignored bool) string {
	if ignored {
		return "ignored_by_rule_id = NULL,"
	}
	return ""
}

// UpdateTagByFilter sets the tag for transactions matching filters, records who set it,
// and returns the count updated.
func (s *SQLXCashflowStore) UpdateTagByFilter(ctx context.Context, filters cashflow.TransactionFilters, tag string, setBy cashflow.TagSetter) (int, error) {
	whereClause, whereArgs := buildCashflowWhereClause(cashflowQueryFromFilters(filters))
	query := s.db.Rebind(fmt.Sprintf(`UPDATE %s SET %s, updated_at = ?%s`, s.tableName, tagAssignment, whereClause))
	args := append(tagAssignmentArgs(tag, setBy), time.Now().UTC())
	args = append(args, whereArgs...)
	return s.exec(ctx, query, args...)
}

// UpdateIgnoredByFilter sets the ignored flag for transactions matching filters and
// returns the count updated. Like the selection path it marks the rows as decided by
// hand, so an ignore rule leaves them alone from then on.
func (s *SQLXCashflowStore) UpdateIgnoredByFilter(ctx context.Context, filters cashflow.TransactionFilters, ignored bool) (int, error) {
	whereClause, whereArgs := buildCashflowWhereClause(cashflowQueryFromFilters(filters))
	query := s.db.Rebind(fmt.Sprintf(
		`UPDATE %s SET ignored = ?, ignore_overridden = ?, %s updated_at = ?%s`,
		s.tableName, ignoredByHandAttribution(ignored), whereClause,
	))
	args := append([]any{ignored, true, time.Now().UTC()}, whereArgs...)
	return s.exec(ctx, query, args...)
}

// UpdatePurposeByIDs sets what the given transactions count as towards the monthly goal,
// skipping rows the purpose cannot apply to, and returns the count updated.
func (s *SQLXCashflowStore) UpdatePurposeByIDs(ctx context.Context, accountID uuid.UUID, ids []uuid.UUID, purpose cashflow.Purpose) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	predicate, predicateArgs := purposeDirectionPredicate(purpose)
	query := fmt.Sprintf(
		`UPDATE %s SET purpose = ?, updated_at = ? WHERE account_id = ? AND id IN (?)%s`,
		s.tableName,
		predicate,
	)
	args := append([]any{string(purpose), time.Now().UTC(), accountID, ids}, predicateArgs...)
	expanded, args, err := sqlx.In(query, args...)
	if err != nil {
		return 0, fmt.Errorf("cashflow store: expand ids: %w", err)
	}
	return s.exec(ctx, s.db.Rebind(expanded), args...)
}

// UpdatePurposeByFilter sets the purpose for transactions matching filters and returns the
// count updated.
func (s *SQLXCashflowStore) UpdatePurposeByFilter(ctx context.Context, filters cashflow.TransactionFilters, purpose cashflow.Purpose) (int, error) {
	whereClause, whereArgs := buildCashflowWhereClause(cashflowQueryFromFilters(filters))
	predicate, predicateArgs := purposeDirectionPredicate(purpose)
	if whereClause == "" && predicate != "" {
		predicate = " WHERE" + strings.TrimPrefix(predicate, " AND")
	}
	statement := s.db.Rebind(fmt.Sprintf(
		`UPDATE %s SET purpose = ?, updated_at = ?%s%s`,
		s.tableName,
		whereClause,
		predicate,
	))
	args := append([]any{string(purpose), time.Now().UTC()}, whereArgs...)
	args = append(args, predicateArgs...)
	return s.exec(ctx, statement, args...)
}

// purposeDirectionPredicate confines a purpose to the direction it can describe. Clearing a
// purpose carries no predicate: a row marked by mistake must be clearable whatever it is.
func purposeDirectionPredicate(purpose cashflow.Purpose) (string, []any) {
	direction := purpose.RequiredDirection()
	if direction == nil {
		return "", nil
	}
	return " AND LOWER(direction) = ?", []any{string(*direction)}
}

func (s *SQLXCashflowStore) exec(ctx context.Context, query string, args ...any) (int, error) {
	res, err := s.db.GetExecutor(ctx).ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("cashflow store: update transactions: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("cashflow store: rows affected: %w", err)
	}
	return int(affected), nil
}

// GetMonthlyAnalytics returns incoming/outgoing/net cashflow totals grouped by month.
func (s *SQLXCashflowStore) GetMonthlyAnalytics(ctx context.Context, filter cashflow.AnalyticsFilter) ([]cashflow.MonthlyAnalyticsPoint, error) {
	monthExpr := "TO_CHAR(DATE_TRUNC('month', date), 'YYYY-MM-01')"

	whereClause, args := buildCashflowAnalyticsWhereClause(filter)
	query := s.db.Rebind(fmt.Sprintf(`
		SELECT
			%s AS month_start,
			COALESCE(SUM(CASE WHEN direction = 'in' THEN amount_cents ELSE 0 END), 0) AS incoming_cents,
			COALESCE(SUM(CASE WHEN direction = 'out' THEN amount_cents ELSE 0 END), 0) AS outgoing_cents
		FROM %s
		%s
		GROUP BY 1
		ORDER BY 1 ASC
	`, monthExpr, s.tableName, whereClause))

	type row struct {
		MonthStart    string `db:"month_start"`
		IncomingCents int64  `db:"incoming_cents"`
		OutgoingCents int64  `db:"outgoing_cents"`
	}
	var rows []row
	if err := sqlx.SelectContext(ctx, s.db.GetExecutor(ctx), &rows, query, args...); err != nil {
		return nil, fmt.Errorf("cashflow store: fetch monthly analytics: %w", err)
	}

	points := make([]cashflow.MonthlyAnalyticsPoint, 0, len(rows))
	for _, r := range rows {
		month, err := time.Parse("2006-01-02", r.MonthStart)
		if err != nil {
			return nil, fmt.Errorf("cashflow store: parse month %q: %w", r.MonthStart, err)
		}
		points = append(points, cashflow.MonthlyAnalyticsPoint{
			Month:         month.UTC(),
			IncomingCents: r.IncomingCents,
			OutgoingCents: r.OutgoingCents,
			NetCents:      r.IncomingCents - r.OutgoingCents,
		})
	}
	return points, nil
}

// ListTags returns every tag the account has used with its transaction count, most used
// first. Untagged rows are not a tag and are left out.
func (s *SQLXCashflowStore) ListTags(ctx context.Context, accountID uuid.UUID) ([]cashflow.TagUsage, error) {
	query := s.db.Rebind(fmt.Sprintf(`
		SELECT TRIM(tag) AS tag, COUNT(1) AS usage_count
		FROM %s
		WHERE account_id = ? AND TRIM(COALESCE(tag, '')) <> ''
		GROUP BY TRIM(tag)
		ORDER BY usage_count DESC, tag ASC
	`, s.tableName))

	type row struct {
		Tag   string `db:"tag"`
		Count int    `db:"usage_count"`
	}
	var rows []row
	if err := sqlx.SelectContext(ctx, s.db.GetExecutor(ctx), &rows, query, accountID); err != nil {
		return nil, fmt.Errorf("cashflow store: list tags: %w", err)
	}

	tags := make([]cashflow.TagUsage, 0, len(rows))
	for _, r := range rows {
		tags = append(tags, cashflow.TagUsage{Tag: r.Tag, Count: r.Count})
	}
	return tags, nil
}

// GetTagDistribution returns cashflow tag totals grouped by direction (combined/incoming/outgoing).
func (s *SQLXCashflowStore) GetTagDistribution(ctx context.Context, filter cashflow.AnalyticsFilter) (*cashflow.TagDistribution, error) {
	whereClause, args := buildCashflowAnalyticsWhereClause(filter)
	query := s.db.Rebind(fmt.Sprintf(`
		SELECT
			COALESCE(NULLIF(TRIM(tag), ''), 'untagged') AS tag_name,
			direction,
			COALESCE(SUM(amount_cents), 0) AS total_cents
		FROM %s
		%s
		GROUP BY tag_name, direction
	`, s.tableName, whereClause))

	type row struct {
		TagName    string `db:"tag_name"`
		Direction  string `db:"direction"`
		TotalCents int64  `db:"total_cents"`
	}
	var rows []row
	if err := sqlx.SelectContext(ctx, s.db.GetExecutor(ctx), &rows, query, args...); err != nil {
		return nil, fmt.Errorf("cashflow store: fetch tag distribution: %w", err)
	}

	combined := make(map[string]int64)
	incoming := make(map[string]int64)
	outgoing := make(map[string]int64)
	for _, r := range rows {
		tag := strings.TrimSpace(r.TagName)
		if tag == "" {
			tag = "untagged"
		}
		combined[tag] += r.TotalCents
		switch r.Direction {
		case "in":
			incoming[tag] += r.TotalCents
		case "out":
			outgoing[tag] += r.TotalCents
		}
	}

	return &cashflow.TagDistribution{
		Combined: sortedTagEntries(combined),
		Incoming: sortedTagEntries(incoming),
		Outgoing: sortedTagEntries(outgoing),
	}, nil
}

// cashflowQuery is the storage-internal filter/sort/paginate shape shared by the
// list and bulk-update paths.
type cashflowQuery struct {
	AccountID       uuid.UUID
	Limit           int
	Offset          int
	SortBy          string
	SortOrder       string
	Q               string
	Description     string
	Note            string
	Source          string
	SourceExact     string
	Direction       string
	Tags            []string
	Untagged        bool
	TagSource       *cashflow.TagSource
	HideIgnored     bool
	ImportID        *uuid.UUID
	IgnoredByRuleID *uuid.UUID
	Purposes        []cashflow.Purpose
	From            *time.Time
	To              *time.Time
}

func cashflowQueryFromList(query cashflow.TransactionListQuery) cashflowQuery {
	direction := ""
	if query.Direction != nil {
		direction = string(*query.Direction)
	}
	return cashflowQuery{
		AccountID:       query.AccountID,
		Limit:           query.Limit,
		Offset:          query.Offset,
		SortBy:          string(query.Sort.Field),
		SortOrder:       strings.ToLower(query.Sort.Direction.SQL()),
		Q:               query.Q,
		Description:     query.Description,
		Note:            query.Note,
		Source:          query.Source,
		SourceExact:     query.SourceExact,
		Direction:       direction,
		Tags:            query.Tags,
		Untagged:        query.Untagged,
		TagSource:       query.TagSource,
		HideIgnored:     query.HideIgnored,
		ImportID:        query.ImportID,
		IgnoredByRuleID: query.IgnoredByRuleID,
		Purposes:        query.Purposes,
		From:            query.From,
		To:              query.To,
	}
}

func cashflowQueryFromFilters(filters cashflow.TransactionFilters) cashflowQuery {
	query := cashflowQuery{
		AccountID:       filters.AccountID,
		Q:               filters.Query,
		Description:     filters.Description,
		Note:            filters.Note,
		Source:          filters.Source,
		SourceExact:     filters.SourceExact,
		Tags:            filters.Tags,
		TagSource:       filters.TagSource,
		ImportID:        filters.ImportID,
		IgnoredByRuleID: filters.IgnoredByRuleID,
		Purposes:        filters.Purposes,
		From:            filters.From,
		To:              filters.To,
	}
	if filters.Direction != nil {
		query.Direction = string(*filters.Direction)
	}
	if filters.Untagged != nil {
		query.Untagged = *filters.Untagged
	}
	if filters.HideIgnored != nil {
		query.HideIgnored = *filters.HideIgnored
	}
	return query
}

func buildCashflowWhereClause(query cashflowQuery) (string, []any) {
	var (
		conditions []string
		args       []any
	)

	appendContains := func(column string, value string) {
		v := strings.TrimSpace(value)
		if v == "" {
			return
		}
		conditions = append(conditions, fmt.Sprintf("LOWER(%s) LIKE ?", column))
		args = append(args, "%"+strings.ToLower(v)+"%")
	}

	// Account scope comes first and is never optional: every filtered read and bulk
	// update must be confined to one account.
	if query.AccountID != uuid.Nil {
		conditions = append(conditions, "account_id = ?")
		args = append(args, query.AccountID)
	}

	appendContains("description", query.Description)
	appendContains("note", query.Note)
	appendContains("source", query.Source)

	// A chosen bank is the whole name, not text inside it: an ignore rule scoped to one
	// bank must not reach a second one whose name happens to contain the first.
	if source := strings.TrimSpace(query.SourceExact); source != "" {
		conditions = append(conditions, "LOWER(source) = ?")
		args = append(args, strings.ToLower(source))
	}

	if direction := strings.TrimSpace(strings.ToLower(query.Direction)); direction != "" {
		conditions = append(conditions, "LOWER(direction) = ?")
		args = append(args, direction)
	}

	// Untagged is one more choice in the tag filter, so it widens the tags picked with it
	// rather than narrowing them: "untagged or groceries", never "untagged and groceries".
	tagConditions := make([]string, 0, len(query.Tags)+1)
	for _, tag := range query.Tags {
		t := strings.TrimSpace(tag)
		if t == "" {
			continue
		}
		tagConditions = append(tagConditions, "LOWER(COALESCE(tag, '')) = ?")
		args = append(args, strings.ToLower(t))
	}
	if query.Untagged {
		tagConditions = append(tagConditions, "TRIM(COALESCE(tag, '')) = ''")
	}
	if len(tagConditions) > 0 {
		conditions = append(conditions, "("+strings.Join(tagConditions, " OR ")+")")
	}

	// Who set a tag only means something for a row that has one.
	if query.TagSource != nil {
		conditions = append(conditions, "(tag_source = ? AND TRIM(COALESCE(tag, '')) <> '')")
		args = append(args, string(*query.TagSource))
	}

	if query.HideIgnored {
		conditions = append(conditions, "ignored = ?")
		args = append(args, false)
	}

	if len(query.Purposes) > 0 {
		placeholders := make([]string, 0, len(query.Purposes))
		for _, purpose := range query.Purposes {
			placeholders = append(placeholders, "?")
			args = append(args, string(purpose))
		}
		conditions = append(conditions, fmt.Sprintf("COALESCE(purpose, '') IN (%s)", strings.Join(placeholders, ", ")))
	}

	if query.ImportID != nil {
		conditions = append(conditions, "import_id = ?")
		args = append(args, *query.ImportID)
	}

	if query.IgnoredByRuleID != nil {
		conditions = append(conditions, "ignored_by_rule_id = ?")
		args = append(args, *query.IgnoredByRuleID)
	}

	if query.From != nil {
		conditions = append(conditions, "date >= ?")
		args = append(args, *query.From)
	}

	if query.To != nil {
		conditions = append(conditions, "date <= ?")
		args = append(args, *query.To)
	}

	if q := strings.TrimSpace(query.Q); q != "" {
		pattern := "%" + strings.ToLower(q) + "%"
		conditions = append(conditions, "(LOWER(description) LIKE ? OR LOWER(note) LIKE ? OR LOWER(COALESCE(tag, '')) LIKE ?)")
		args = append(args, pattern, pattern, pattern)
	}

	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func buildCashflowAnalyticsWhereClause(filter cashflow.AnalyticsFilter) (string, []any) {
	var (
		conditions []string
		args       []any
	)
	// Analytics are per-account aggregates; without this predicate every total would
	// silently sum across accounts.
	if filter.AccountID != uuid.Nil {
		conditions = append(conditions, "account_id = ?")
		args = append(args, filter.AccountID)
	}
	if !filter.IncludeIgnored {
		conditions = append(conditions, "ignored = ?")
		args = append(args, false)
	}
	if filter.From != nil {
		conditions = append(conditions, "date >= ?")
		args = append(args, *filter.From)
	}
	if filter.To != nil {
		conditions = append(conditions, "date <= ?")
		args = append(args, *filter.To)
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func normalizeCashflowSortBy(sortBy string) string {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "description":
		return "description"
	case "note":
		return "note"
	case "tag":
		return "tag"
	case "source":
		return "source"
	case "amount":
		return "amount_cents"
	default:
		return "date"
	}
}

func normalizeSortOrder(sortOrder string) string {
	if strings.ToLower(strings.TrimSpace(sortOrder)) == "asc" {
		return "ASC"
	}
	return "DESC"
}

func sortedTagEntries(input map[string]int64) []cashflow.TagDistributionEntry {
	out := make([]cashflow.TagDistributionEntry, 0, len(input))
	for tag, total := range input {
		out = append(out, cashflow.TagDistributionEntry{Tag: tag, TotalCents: total})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalCents == out[j].TotalCents {
			return out[i].Tag < out[j].Tag
		}
		return out[i].TotalCents > out[j].TotalCents
	})
	return out
}

func parseCashflowRows(rows *sqlx.Rows) ([]*cashflow.Transaction, error) {
	transactions := []*cashflow.Transaction{}
	for rows.Next() {
		var tx cashflow.Transaction
		if err := rows.StructScan(&tx); err != nil {
			return nil, fmt.Errorf("cashflow store: scan transaction: %w", err)
		}
		transactions = append(transactions, &tx)
	}
	return transactions, rows.Err()
}
