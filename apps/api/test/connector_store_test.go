//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/connector"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/sorting"
	"github.com/lennardclaproth/ta11y/internal/storage"
)

func seedOAuthClient(t *testing.T, store *storage.SQLXConnectorStore, name string) *connector.Client {
	t.Helper()
	client := &connector.Client{ID: uuid.New(), Name: name, RedirectURIs: []string{"https://claude.ai/cb"}, CreatedAt: time.Now().UTC()}
	if err := store.CreateClient(t.Context(), client); err != nil {
		t.Fatalf("create client: %v", err)
	}
	return client
}

func seedGrantWithTokens(t *testing.T, store *storage.SQLXConnectorStore, accountID, clientID uuid.UUID) (uuid.UUID, *connector.Token) {
	t.Helper()
	now := time.Now().UTC()
	grantID, err := store.UpsertGrant(t.Context(), &connector.Grant{ID: uuid.New(), AccountID: accountID, ClientID: clientID, Scopes: "read write", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("upsert grant: %v", err)
	}
	access := &connector.Token{ID: uuid.New(), GrantID: grantID, Kind: connector.TokenKindAccess, TokenHash: uuid.NewString()[:32] + uuid.NewString()[:32], Scopes: "read write", IssuedAt: now, ExpiresAt: now.Add(time.Hour)}
	refresh := &connector.Token{ID: uuid.New(), GrantID: grantID, Kind: connector.TokenKindRefresh, TokenHash: uuid.NewString()[:32] + uuid.NewString()[:32], Scopes: "read write", IssuedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
	if err := store.CreateTokens(t.Context(), []*connector.Token{access, refresh}); err != nil {
		t.Fatalf("create tokens: %v", err)
	}
	return grantID, access
}

// Re-authorizing the same client must update the one live grant rather than add a
// second connected app.
func TestConnectorUpsertGrantKeepsOneLiveGrantPerClient(t *testing.T) {
	db := newTestDB(t)
	accountID := seedAccount(t, db, "me", "me@example.com")
	store := storage.NewSQLXConnectorStore(db)
	client := seedOAuthClient(t, store, "Claude")

	first, _ := seedGrantWithTokens(t, store, accountID, client.ID)
	second, _ := seedGrantWithTokens(t, store, accountID, client.ID)
	if first != second {
		t.Fatalf("second authorization created grant %s, want the existing %s", second, first)
	}

	apps, err := store.ListConnectedApps(t.Context(), accountID)
	if err != nil {
		t.Fatalf("list connected apps: %v", err)
	}
	if len(apps) != 1 || apps[0].ClientName != "Claude" {
		t.Fatalf("connected apps = %+v, want one Claude", apps)
	}
}

// Revoking a connected app revokes every token under it, and only the owner can.
func TestConnectorRevokeGrantRevokesItsTokens(t *testing.T) {
	db := newTestDB(t)
	mine := seedAccount(t, db, "mine", "mine@example.com")
	theirs := seedAccount(t, db, "theirs", "theirs@example.com")
	store := storage.NewSQLXConnectorStore(db)
	client := seedOAuthClient(t, store, "Claude")
	grantID, access := seedGrantWithTokens(t, store, mine, client.ID)

	if n, err := store.RevokeGrant(t.Context(), theirs, grantID, time.Now().UTC()); err != nil || n != 0 {
		t.Fatalf("another account revoked the grant: n = %d, err = %v", n, err)
	}
	if n, err := store.RevokeGrant(t.Context(), mine, grantID, time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("revoke grant: n = %d, err = %v", n, err)
	}

	got, err := store.GetTokenGrant(t.Context(), access.TokenHash)
	if err != nil {
		t.Fatalf("get token grant: %v", err)
	}
	if got == nil || got.Token.RevokedAt == nil || got.Grant.RevokedAt == nil {
		t.Fatalf("token grant = %+v, want token and grant revoked", got)
	}
	if apps, _ := store.ListConnectedApps(t.Context(), mine); len(apps) != 0 {
		t.Fatalf("revoked app still listed: %+v", apps)
	}
}

// An authorization code redeems once.
func TestConnectorConsumeCodeIsSingleUse(t *testing.T) {
	db := newTestDB(t)
	accountID := seedAccount(t, db, "me", "me@example.com")
	store := storage.NewSQLXConnectorStore(db)
	client := seedOAuthClient(t, store, "Claude")
	code := &connector.AuthorizationCode{
		CodeHash: uuid.NewString()[:32] + uuid.NewString()[:32], AccountID: accountID, ClientID: client.ID,
		RedirectURI: "https://claude.ai/cb", CodeChallenge: "challenge", Scopes: "read",
		ExpiresAt: time.Now().UTC().Add(time.Minute),
	}
	if err := store.CreateCode(t.Context(), code); err != nil {
		t.Fatalf("create code: %v", err)
	}
	first, err := store.ConsumeCode(t.Context(), code.CodeHash, time.Now().UTC())
	if err != nil || first == nil || first.AccountID != accountID {
		t.Fatalf("first consume = %+v, %v", first, err)
	}
	second, err := store.ConsumeCode(t.Context(), code.CodeHash, time.Now().UTC())
	if err != nil || second != nil {
		t.Fatalf("second consume = %+v, %v; want nothing", second, err)
	}
}

// seedDistinctTransaction is seedTransaction for a test that needs several rows: each
// gets its own checksum, which the ledger deduplicates on.
func seedDistinctTransaction(t *testing.T, db *storage.DB, accountID uuid.UUID, description string) uuid.UUID {
	t.Helper()
	now := time.Now().UTC()
	tx := &cashflow.Transaction{
		ID: uuid.New(), AccountID: accountID, Description: description, Source: "manual",
		Direction: cashflow.CashOut, AmountCents: money.Price(1000), Date: now,
		Checksum: uuid.NewString(), CreatedAt: now, UpdatedAt: now,
	}
	if _, err := storage.NewSQLXCashflowStore(db).CreateTransactions(t.Context(), []*cashflow.Transaction{tx}); err != nil {
		t.Fatalf("create transaction: %v", err)
	}
	return tx.ID
}

// Tags set by a connector record the client, a tag set by the person resets that, and
// the tag_source filter tells them apart.
func TestCashflowTagSourceIsRecordedAndFiltered(t *testing.T) {
	db := newTestDB(t)
	accountID := seedCashflowAccount(t, db, "me@example.com")
	byConnector := seedDistinctTransaction(t, db, accountID, "supermarket")
	byUser := seedDistinctTransaction(t, db, accountID, "rent")
	seedDistinctTransaction(t, db, accountID, "untagged")
	store := storage.NewSQLXCashflowStore(db)
	clientID := uuid.New()

	if _, err := store.UpdateTagByIDs(t.Context(), accountID, []uuid.UUID{byConnector, byUser}, "groceries", cashflow.TaggedByConnector(clientID, "Claude")); err != nil {
		t.Fatalf("tag by connector: %v", err)
	}
	if _, err := store.UpdateTagByIDs(t.Context(), accountID, []uuid.UUID{byUser}, "housing", cashflow.TaggedByUser()); err != nil {
		t.Fatalf("tag by user: %v", err)
	}

	list := func(source cashflow.TagSource) []*cashflow.Transaction {
		t.Helper()
		result, err := store.ListTransactions(t.Context(), cashflow.TransactionListQuery{
			AccountID: accountID,
			Sort:      sorting.Sort{Field: "date", Direction: sorting.DESC},
			TagSource: &source,
		})
		if err != nil {
			t.Fatalf("list transactions: %v", err)
		}
		return result.Transactions
	}

	connectorRows := list(cashflow.TagSourceConnector)
	if len(connectorRows) != 1 || connectorRows[0].ID != byConnector {
		t.Fatalf("connector-tagged rows = %d, want only the supermarket", len(connectorRows))
	}
	if got := connectorRows[0]; got.TagSourceClientID == nil || *got.TagSourceClientID != clientID || got.TagSourceClientName == nil || *got.TagSourceClientName != "Claude" {
		t.Fatalf("connector attribution = %v / %v", got.TagSourceClientID, got.TagSourceClientName)
	}

	userRows := list(cashflow.TagSourceUser)
	if len(userRows) != 1 || userRows[0].ID != byUser {
		t.Fatalf("user-tagged rows = %d, want only the re-tagged rent (untagged rows excluded)", len(userRows))
	}
	if userRows[0].TagSourceClientID != nil || userRows[0].TagSourceClientName != nil {
		t.Fatal("a tag set by the person must clear the connector attribution")
	}
}

// The sweep removes registrations nobody was ever shown or connected, and only those.
func TestConnectorDeleteUnusedClientsKeepsConnectedOnes(t *testing.T) {
	db := newTestDB(t)
	accountID := seedAccount(t, db, "me", "me@example.com")
	store := storage.NewSQLXConnectorStore(db)
	unused := seedOAuthClient(t, store, "Abandoned")
	denied := seedOAuthClient(t, store, "ChatGPT")
	if err := store.MarkClientPresented(t.Context(), denied.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	connected := seedOAuthClient(t, store, "Claude")
	grantID, _ := seedGrantWithTokens(t, store, accountID, connected.ID)
	if _, err := store.RevokeGrant(t.Context(), accountID, grantID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	removed, err := store.DeleteUnusedClients(t.Context(), time.Now().UTC().Add(time.Minute))
	if err != nil || removed != 1 {
		t.Fatalf("removed = %d, err = %v; want only the never-connected client", removed, err)
	}
	if got, _ := store.GetClient(t.Context(), unused.ID); got != nil {
		t.Fatal("the unused client is still there")
	}
	if got, _ := store.GetClient(t.Context(), connected.ID); got == nil {
		t.Fatal("a client that was connected once must stay, so its id keeps working")
	}
	if got, _ := store.GetClient(t.Context(), denied.ID); got == nil {
		t.Fatal("a client shown on the consent screen must stay, so its id keeps working")
	}
}
