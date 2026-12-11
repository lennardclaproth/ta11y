package parsers

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/money"
	"github.com/lennardclaproth/ta11y/internal/vendor"
)

const ingHeader = `"Date";"Name / Description";"Account";"Counterparty";"Code";"Debit/credit";"Amount (EUR)";"Transaction type";"Notifications"`

func TestIngParser_ParseAll_HappyPath(t *testing.T) {
	input := "\ufeff" + ingHeader + `
"20250621";"Albert Heijn 1234";"NL00INGB0000000001";"";"BA";"Debit";"23,45";"Payment terminal";"Pasvolgnr: 001"
"20250625";"Werkgever BV";"NL00INGB0000000001";"NL00RABO0000000002";"GT";"Credit";"2500,00";"Online banking";"Salaris juni"
`

	seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("ParseAll returned error: %v", err)
	}

	var got []cashflow.TransactionData
	for txd, rowErr := range seq {
		if rowErr != nil {
			t.Fatalf("row %d: %v", txd.RowNumber, rowErr)
		}
		got = append(got, txd)
	}

	if len(got) != 2 {
		t.Fatalf("expected 2 parsed rows, got %d", len(got))
	}
	if got[0].Description != "Albert Heijn 1234" || got[0].Direction != cashflow.CashOut {
		t.Fatalf("unexpected row 1: %+v", got[0])
	}
	wantOut, _ := money.NewPrice(23.45)
	if got[0].Amount != wantOut {
		t.Fatalf("expected row 1 amount %v, got %v", wantOut, got[0].Amount)
	}
	if got[0].Note != "Pasvolgnr: 001" {
		t.Fatalf("unexpected row 1 note: %s", got[0].Note)
	}
	if got[1].Direction != cashflow.CashIn || got[1].Date.Format("2006-01-02") != "2025-06-25" {
		t.Fatalf("unexpected row 2: %+v", got[1])
	}
	if got[0].RowNumber != 1 || got[1].RowNumber != 2 {
		t.Fatalf("expected row numbers 1 and 2, got %d and %d", got[0].RowNumber, got[1].RowNumber)
	}
}

func TestIngParser_ParseAll_MissingRequiredHeader(t *testing.T) {
	input := `"Date";"Name / Description";"Amount (EUR)"
"20250621";"Albert Heijn 1234";"23,45"
`

	_, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if !errors.Is(err, ErrMissingHeader) {
		t.Fatalf("expected ErrMissingHeader, got %v", err)
	}
}

func TestIngParser_ParseAll_OtherExportIsNotRecognised(t *testing.T) {
	input := `Date,Time,Value date,Product,ISIN,Description,FX,Change,,Balance,,Order Id
21-06-2025,09:00,21-06-2025,,,Deposit,,EUR,100.00,EUR,100.00,
`

	_, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if !errors.Is(err, ErrMissingHeader) {
		t.Fatalf("expected ErrMissingHeader, got %v", err)
	}
}

func TestIngParser_ParseAll_EmptyFileIsNotRecognised(t *testing.T) {
	_, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader("")))
	if !errors.Is(err, ErrMissingHeader) {
		t.Fatalf("expected ErrMissingHeader, got %v", err)
	}
}

func TestIngParser_ParseAll_UnreadableRowIsYieldedWithItsError(t *testing.T) {
	input := ingHeader + `
"20250621";"Albert Heijn 1234";"";"";"BA";"Debit";"23,45";"Payment terminal";""
"not-a-date";"Broken row";"";"";"BA";"Debit";"1,00";"Payment terminal";""
"20250623";"Jumbo";"";"";"BA";"Sideways";"4,00";"Payment terminal";""
"20250624";"Etos";"";"";"BA";"Debit";"5,10";"Payment terminal";""
`

	seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("ParseAll returned error: %v", err)
	}

	var parsed, failed []int
	for txd, rowErr := range seq {
		if rowErr != nil {
			failed = append(failed, txd.RowNumber)
			continue
		}
		parsed = append(parsed, txd.RowNumber)
	}

	if len(parsed) != 2 || parsed[0] != 1 || parsed[1] != 4 {
		t.Fatalf("expected rows 1 and 4 parsed, got %v", parsed)
	}
	if len(failed) != 2 || failed[0] != 2 || failed[1] != 3 {
		t.Fatalf("expected rows 2 and 3 failed, got %v", failed)
	}
}

const ingCreditCardHeader = `"Date";"Name / Description";"Transaction type";"Debit/credit";"Amount (EUR)";"Notifications";"Card number"`

func TestIngParser_ParseAll_CreditCardStatement(t *testing.T) {
	input := "\ufeff" + ingCreditCardHeader + `
"2026-09-30";"SOME SHOP Berlin DEU";"Debit";"Debit";"3.39";"Transaction date: 29/09/2026, Card number: 1234 **** **** 0000";"1234 **** **** 0000"
"2026-09-16";"SOME SERVICE SAN FRANCISCO USA";"Debit";"Debit";"4.43";"Transaction date: 16/09/2026, Card number: 1234 **** **** 0000, Amount: 5.00 USD, Exchange rate: 0.867678, Fee (EUR): 0.09";"1234 **** **** 0000"
"2026-09-22";"SOME SHOP Online DEU";"Payment";"Credit";"87.96";"Transaction date: 21/09/2026, Card number: 1234 **** **** 0000";"1234 **** **** 0000"
"2026-08-29";"Transfer to credit card";"Miscellaneous";"Credit";"1,160.00";"";""
`

	seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("ParseAll returned error: %v", err)
	}

	var got []cashflow.TransactionData
	for txd, rowErr := range seq {
		if rowErr != nil {
			t.Fatalf("row %d: %v", txd.RowNumber, rowErr)
		}
		got = append(got, txd)
	}

	if len(got) != 4 {
		t.Fatalf("expected 4 parsed rows, got %d", len(got))
	}
	for i, txd := range got {
		if strings.Contains(txd.Note, "1234") {
			t.Fatalf("row %d note keeps the card number: %q", i+1, txd.Note)
		}
		if txd.AccountType == nil || *txd.AccountType != cashflow.AccountTypeCredit {
			t.Fatalf("row %d: expected credit account type, got %v", i+1, txd.AccountType)
		}
	}

	wantDebit, _ := money.NewPrice(3.39)
	if got[0].Direction != cashflow.CashOut || got[0].Amount != wantDebit ||
		got[0].Date.Format("2006-01-02") != "2026-09-30" {
		t.Fatalf("unexpected debit row: %+v", got[0])
	}
	if got[0].Note != "Transaction date: 29/09/2026" {
		t.Fatalf("unexpected debit note: %q", got[0].Note)
	}
	if got[1].Note != "Transaction date: 16/09/2026, Amount: 5.00 USD, Exchange rate: 0.867678, Fee (EUR): 0.09" {
		t.Fatalf("unexpected foreign-currency note: %q", got[1].Note)
	}
	wantPayment, _ := money.NewPrice(87.96)
	if got[2].Direction != cashflow.CashIn || got[2].Amount != wantPayment {
		t.Fatalf("unexpected payment row: %+v", got[2])
	}
	wantSettlement, _ := money.NewPrice(1160.00)
	if got[3].Direction != cashflow.CashIn || got[3].Amount != wantSettlement || got[3].Note != "" {
		t.Fatalf("unexpected settlement row: %+v", got[3])
	}
}

func TestIngParser_ParseAll_BankStatementKeepsCheckingFormat(t *testing.T) {
	input := ingHeader + `
"20250621";"Albert Heijn 1234";"NL00INGB0000000001";"";"BA";"Debit";"692,16";"Payment terminal";"Card number: 1234"
`

	seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("ParseAll returned error: %v", err)
	}

	for txd, rowErr := range seq {
		if rowErr != nil {
			t.Fatalf("row %d: %v", txd.RowNumber, rowErr)
		}
		want, _ := money.NewPrice(692.16)
		if txd.Amount != want || txd.Date.Format("2006-01-02") != "2025-06-21" {
			t.Fatalf("unexpected bank row: %+v", txd)
		}
		if txd.Note != "Card number: 1234" {
			t.Fatalf("bank note changed: %q", txd.Note)
		}
		if txd.AccountType == nil || *txd.AccountType != cashflow.AccountTypeChecking {
			t.Fatalf("expected checking account type, got %v", txd.AccountType)
		}
	}
}

func TestIngParser_ParseAll_UnreadableCreditCardRowIsYieldedWithItsError(t *testing.T) {
	input := ingCreditCardHeader + `
"2026-09-30";"SOME SHOP Berlin DEU";"Debit";"Debit";"3.39";"";""
"20260930";"Bank date format";"Debit";"Debit";"1.00";"";""
"2026-09-29";"Bad amount";"Debit";"Debit";"abc";"";""
"2026-09-28";"SOME SHOP Online DEU";"Payment";"Credit";"2.50";"";""
`

	seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("ParseAll returned error: %v", err)
	}

	var parsed, failed []int
	for txd, rowErr := range seq {
		if rowErr != nil {
			failed = append(failed, txd.RowNumber)
			continue
		}
		parsed = append(parsed, txd.RowNumber)
	}

	if len(parsed) != 2 || parsed[0] != 1 || parsed[1] != 4 {
		t.Fatalf("expected rows 1 and 4 parsed, got %v", parsed)
	}
	if len(failed) != 2 || failed[0] != 2 || failed[1] != 3 {
		t.Fatalf("expected rows 2 and 3 failed, got %v", failed)
	}
}

func TestRedactCardNumbers(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"middle", "Transaction date: 29/09/2026, Card number: 1234 **** **** 0000, Fee (EUR): 0.09", "Transaction date: 29/09/2026, Fee (EUR): 0.09"},
		{"start", "Card number: 1234 **** **** 0000, Transaction date: 29/09/2026", "Transaction date: 29/09/2026"},
		{"only segment", "Card number: 1234 **** **** 0000", ""},
		{"different case", "Transaction date: 29/09/2026, CARD NUMBER: 1234 **** **** 0000", "Transaction date: 29/09/2026"},
		{"no comma-space separator", "Transaction date: 29/09/2026,Card number: 1234 **** **** 0000,Amount: 5.00 USD", "Transaction date: 29/09/2026, Amount: 5.00 USD"},
		{"space separated", "Transaction date: 29/09/2026 Card number: 1234 **** **** 0000 Amount: 5.00 USD", "Transaction date: 29/09/2026 Amount: 5.00 USD"},
		{"after other text in segment", "Paid with card number: 1234 **** **** 0000, Fee (EUR): 0.09", "Paid with, Fee (EUR): 0.09"},
		{"unmasked number", "Transaction date: 29/09/2026, Card 1234 5678 9012 3456, Amount: 1,234.00 USD, Exchange rate: 0.867678", "Transaction date: 29/09/2026, Card **** 3456, Amount: 1,234.00 USD, Exchange rate: 0.867678"},
		{"nothing to remove", "Transaction date: 16/09/2026, Amount: 5.00 USD", "Transaction date: 16/09/2026, Amount: 5.00 USD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactCardNumbers(tc.in); got != tc.want {
				t.Fatalf("redactCardNumbers(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIngParser_ParseAll_CreditCardMasksUnmaskedNumberInDescription(t *testing.T) {
	input := ingCreditCardHeader + `
"2026-09-30";"SOME SHOP 1234567812345678 DEU";"Debit";"Debit";"3.39";"Card 1234567812345678";"1234 **** **** 0000"
`
	txd := parseSingleIngRow(t, input)
	if txd.Description != "SOME SHOP **** 5678 DEU" {
		t.Fatalf("unexpected description: %q", txd.Description)
	}
	if txd.Note != "Card **** 5678" {
		t.Fatalf("unexpected note: %q", txd.Note)
	}
}

func TestIngParser_ParseAll_Amounts(t *testing.T) {
	cases := []struct {
		name, header, row string
		want              float64
		fails             bool
	}{
		{"card millions", ingCreditCardHeader, `"2026-09-30";"SOME SHOP";"Debit";"Debit";"1,234,567.89";"";""`, 1234567.89, false},
		{"card empty", ingCreditCardHeader, `"2026-09-30";"SOME SHOP";"Debit";"Debit";"";"";""`, 0, true},
		{"card space thousands", ingCreditCardHeader, `"2026-09-30";"SOME SHOP";"Debit";"Debit";"1 160.00";"";""`, 0, true},
		{"card trailing text", ingCreditCardHeader, `"2026-09-30";"SOME SHOP";"Debit";"Debit";"3.39abc";"";""`, 0, true},
		{"card european format", ingCreditCardHeader, `"2026-09-30";"SOME SHOP";"Debit";"Debit";"1.160,00";"";""`, 0, true},
		{"bank thousands dot", ingHeader, `"20250621";"Albert Heijn";"";"";"BA";"Debit";"1.234,56";"Payment terminal";""`, 0, true},
		{"bank empty", ingHeader, `"20250621";"Albert Heijn";"";"";"BA";"Debit";"";"Payment terminal";""`, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(tc.header + "\n" + tc.row + "\n")))
			if err != nil {
				t.Fatalf("ParseAll returned error: %v", err)
			}
			rows := 0
			for txd, rowErr := range seq {
				rows++
				if tc.fails {
					if rowErr == nil {
						t.Fatalf("expected row error, got amount %v", txd.Amount)
					}
					continue
				}
				if rowErr != nil {
					t.Fatalf("row error: %v", rowErr)
				}
				want, _ := money.NewPrice(tc.want)
				if txd.Amount != want {
					t.Fatalf("expected amount %v, got %v", want, txd.Amount)
				}
			}
			if rows != 1 {
				t.Fatalf("expected 1 row, got %d", rows)
			}
		})
	}
}

func TestIngParser_ParseAll_CardHeaderMatchedIgnoringCaseAndSpaces(t *testing.T) {
	input := `"Date";"Name / Description";"Transaction type";"Debit/credit";"Amount (EUR)";"Notifications";" CARD NUMBER "
"2026-09-30";"SOME SHOP Berlin DEU";"Debit";"Debit";"1,160.00";"Transaction date: 29/09/2026, Card number: 1234 **** **** 0000";"1234 **** **** 0000"
`
	txd := parseSingleIngRow(t, input)
	want, _ := money.NewPrice(1160)
	if txd.Amount != want || txd.Note != "Transaction date: 29/09/2026" {
		t.Fatalf("unexpected row: %+v", txd)
	}
	if txd.AccountType == nil || *txd.AccountType != cashflow.AccountTypeCredit {
		t.Fatalf("expected credit account type, got %v", txd.AccountType)
	}
}

func TestIngParser_ParseAll_BankFormatWithCardColumnStillRedacts(t *testing.T) {
	input := `"Date";"Name / Description";" account ";"Debit/credit";"Amount (EUR)";"Notifications";"Card Number"
"20250621";"Albert Heijn";"NL00INGB0000000001";"Debit";"23,45";"Card number: 1234 **** **** 0000, Pasvolgnr: 001";"1234 **** **** 0000"
`
	txd := parseSingleIngRow(t, input)
	if txd.Note != "Pasvolgnr: 001" {
		t.Fatalf("expected card number removed, got %q", txd.Note)
	}
	if txd.AccountType == nil || *txd.AccountType != cashflow.AccountTypeChecking {
		t.Fatalf("expected checking account type, got %v", txd.AccountType)
	}
}

// An overlapping export carries the same rows again; they must produce the same dedup
// identity so the import counts them as duplicates.
func TestIngParser_ParseAll_OverlappingCardExportsShareDedupKeys(t *testing.T) {
	september := ingCreditCardHeader + `
"2026-09-30";"SOME SHOP Berlin DEU";"Debit";"Debit";"3.39";"Transaction date: 29/09/2026, Card number: 1234 **** **** 0000";"1234 **** **** 0000"
"2026-09-16";"SOME SERVICE SAN FRANCISCO USA";"Debit";"Debit";"4.43";"Transaction date: 16/09/2026, Card number: 1234 **** **** 0000, Amount: 5.00 USD, Exchange rate: 0.867678, Fee (EUR): 0.09";"1234 **** **** 0000"
`
	october := ingCreditCardHeader + `
"2026-10-02";"SOME CAFE Berlin DEU";"Debit";"Debit";"2.80";"Transaction date: 01/10/2026, Card number: 1234 **** **** 0000";"1234 **** **** 0000"
"2026-09-30";"SOME SHOP Berlin DEU";"Debit";"Debit";"3.39";"Transaction date: 29/09/2026, Card number: 1234 **** **** 0000";"1234 **** **** 0000"
"2026-09-16";"SOME SERVICE SAN FRANCISCO USA";"Debit";"Debit";"4.43";"Transaction date: 16/09/2026, Card number: 1234 **** **** 0000, Amount: 5.00 USD, Exchange rate: 0.867678, Fee (EUR): 0.09";"1234 **** **** 0000"
`
	keys := func(input string) []string {
		seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
		if err != nil {
			t.Fatalf("ParseAll returned error: %v", err)
		}
		var out []string
		for txd, rowErr := range seq {
			if rowErr != nil {
				t.Fatalf("row %d: %v", txd.RowNumber, rowErr)
			}
			out = append(out, strings.Join(txd.DedupKey(), "|"))
		}
		return out
	}
	first, second := keys(september), keys(october)
	if len(first) != 2 || len(second) != 3 || first[0] != second[1] || first[1] != second[2] {
		t.Fatalf("overlapping rows differ:\n%v\n%v", first, second)
	}
}

func parseSingleIngRow(t *testing.T, input string) cashflow.TransactionData {
	t.Helper()
	seq, err := NewIngParser().ParseAll(io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("ParseAll returned error: %v", err)
	}
	var got []cashflow.TransactionData
	for txd, rowErr := range seq {
		if rowErr != nil {
			t.Fatalf("row %d: %v", txd.RowNumber, rowErr)
		}
		got = append(got, txd)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	return got[0]
}

func TestCreateCsvParser_ING(t *testing.T) {
	p, err := CreateCsvParser(vendor.VendorING)
	if err != nil {
		t.Fatalf("CreateCsvParser returned error: %v", err)
	}
	if _, ok := p.(*IngParser); !ok {
		t.Fatalf("expected *IngParser, got %T", p)
	}
}
