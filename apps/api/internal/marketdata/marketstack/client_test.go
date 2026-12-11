package marketstack

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lennardclaproth/ta11y/internal/marketdata"
)

// eodPage renders one EOD response page with count rows.
func eodPage(total, count int) string {
	rows := make([]string, count)
	for i := range rows {
		rows[i] = `{"symbol":"TDT.AS","date":"2026-02-06T00:00:00+0000","open":80,"close":81,"split_factor":1,"high":82,"low":79,"volume":100}`
	}
	return fmt.Sprintf(`{"pagination":{"limit":1000,"offset":0,"count":%d,"total":%d},"data":[%s]}`,
		count, total, strings.Join(rows, ","))
}

func eodServer(t *testing.T, pages ...string) (*httptest.Server, *[]string) {
	t.Helper()
	var offsets []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offsets = append(offsets, r.URL.Query().Get("offset"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(pages[min(len(offsets), len(pages))-1]))
	}))
	t.Cleanup(server.Close)
	return server, &offsets
}

func TestGetEODPagesUntilTheTotalAndDeductsOneTokenPerPage(t *testing.T) {
	server, offsets := eodServer(t, eodPage(1500, 1000), eodPage(1500, 500))
	store := &stubProviderStore{baseURI: server.URL + "/v2"}
	client := NewMarketStackClient(store, marketdata.ProviderMarketStack)

	rows := 0
	for _, err := range client.GetEOD(t.Context(), []string{"TDT.AS"}, nil, nil) {
		if err != nil {
			t.Fatalf("GetEOD: %v", err)
		}
		rows++
	}

	if rows != 1500 {
		t.Fatalf("rows = %d, want 1500", rows)
	}
	if got := strings.Join(*offsets, ","); got != "0,1000" {
		t.Fatalf("offsets = %s, want 0,1000", got)
	}
	if store.deducted != 2 {
		t.Fatalf("deducted = %d tokens, want 2", store.deducted)
	}
}

// eodPageWithRows renders a page whose reported count differs from the rows it carries.
func eodPageWithRows(total, count, rows int) string {
	page := eodPage(total, rows)
	return strings.Replace(page, fmt.Sprintf(`"count":%d`, rows), fmt.Sprintf(`"count":%d`, count), 1)
}

// The pagination numbers come from the provider's response, so a broken or hostile one
// must stop the sync instead of overflowing the offset or the token count, or silently
// skipping rows.
func TestGetEODRefusesImplausiblePagination(t *testing.T) {
	cases := map[string]struct {
		body string
		// wantDeducted is the token count deducted before the refusal: an implausible
		// total is refused before any tokens are deducted.
		wantDeducted int32
	}{
		"total above int32":          {eodPage(math.MaxInt32+1, 1), 0},
		"negative total":             {eodPage(-5, 1), 0},
		"count above limit":          {eodPage(5000, 1001), 5},
		"negative count":             {eodPageWithRows(5000, -1, 1), 5},
		"count without rows":         {eodPageWithRows(5000, 5, 0), 5},
		"count above limit, no rows": {eodPageWithRows(5000, 5000, 0), 5},
		"count does not match rows":  {eodPageWithRows(5000, 1000, 400), 5},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			server, offsets := eodServer(t, tc.body)
			store := &stubProviderStore{baseURI: server.URL + "/v2"}
			client := NewMarketStackClient(store, marketdata.ProviderMarketStack)

			rows := 0
			var gotErr error
			for _, err := range client.GetEOD(t.Context(), []string{"TDT.AS"}, nil, nil) {
				if err != nil {
					gotErr = err
					continue
				}
				rows++
			}
			if gotErr == nil || !strings.Contains(gotErr.Error(), "implausible") {
				t.Fatalf("err = %v, want an implausible-pagination error", gotErr)
			}
			if rows != 0 {
				t.Fatalf("rows = %d, want 0", rows)
			}
			if len(*offsets) != 1 {
				t.Fatalf("requests = %d, want 1", len(*offsets))
			}
			if store.deducted != tc.wantDeducted {
				t.Fatalf("deducted = %d tokens, want %d", store.deducted, tc.wantDeducted)
			}
		})
	}
}
