package parsers

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lennardclaproth/ta11y/internal/cashflow"
	"github.com/lennardclaproth/ta11y/internal/money"
)

// IngParser parses ING CSV files and constructs Transactions. It reads both ING exports:
// the bank account statement and the credit card statement, told apart by their header.
type IngParser struct {
	headerToColumn map[string]int
	accountType    *cashflow.AccountType
	// creditCard is set by parseHeader when the file is the credit card export, which
	// writes dates as 2006-01-02 and amounts with a dot decimal and comma thousands.
	creditCard bool
	// hasCardColumn is set whenever the header carries a card number column, whatever
	// format was detected: card numbers are then redacted from every row.
	hasCardColumn bool
}

func NewIngParser() *IngParser {
	return &IngParser{headerToColumn: make(map[string]int)}
}

func (p *IngParser) ParseAll(rc io.ReadCloser) (iter.Seq2[cashflow.TransactionData, error], error) {
	raw, err := io.ReadAll(rc)
	closeErr := rc.Close()
	if err != nil {
		if closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	// A UTF-8 byte order mark has to go before the CSV reader sees it: in front of a
	// quoted header it stops the quote from opening the field, and "Date" stays unmatched.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	csvReader := csv.NewReader(bytes.NewReader(raw))
	csvReader.Comma = ';'
	csvReader.LazyQuotes = true
	csvReader.TrimLeadingSpace = true
	header, err := csvReader.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: the file has no header row", ErrMissingHeader)
		}
		return nil, err
	}
	if err := p.parseHeader(header); err != nil {
		return nil, err
	}
	seq := func(yield func(cashflow.TransactionData, error) bool) {
		rowNumber := 1 // first data row after header
		for {
			record, err := csvReader.Read()
			if errors.Is(err, io.EOF) {
				return
			}
			var td cashflow.TransactionData
			if err == nil {
				td, err = p.ParseRow(record, rowNumber, uuid.Nil)
			}
			td.RowNumber = rowNumber
			if !yield(td, err) {
				return
			}
			rowNumber++
		}
	}

	return seq, nil
}

// ingRequiredHeaders are the columns of ING's "Download transactions" CSV a row is read
// from. Notifications is optional: an empty note is still a valid transaction.
var ingRequiredHeaders = []string{"Date", "Name / Description", "Debit/credit", "Amount (EUR)"}

// parseHeader maps the header row to column indexes and refuses a file that lacks any
// required column, which is what tells a wrong export apart from a damaged one.
func (p *IngParser) parseHeader(headers []string) error {
	p.headerToColumn = make(map[string]int, len(headers))
	for i, h := range headers {
		p.headerToColumn[strings.TrimSpace(h)] = i
	}
	for _, key := range ingRequiredHeaders {
		if _, ok := p.headerToColumn[key]; !ok {
			return fmt.Errorf("%w: %s", ErrMissingHeader, key)
		}
	}
	// The credit card export is the one with a card number column and no account
	// column; the required headers are the same in both. Both names are matched
	// ignoring case and spaces.
	var hasAccount bool
	p.hasCardColumn = false
	for h := range p.headerToColumn {
		switch strings.ToLower(strings.ReplaceAll(h, " ", "")) {
		case "cardnumber":
			p.hasCardColumn = true
		case "account":
			hasAccount = true
		}
	}
	p.creditCard = p.hasCardColumn && !hasAccount
	acct := cashflow.AccountTypeChecking
	if p.creditCard {
		acct = cashflow.AccountTypeCredit
	}
	p.accountType = &acct
	return nil
}

// ParseRow parses a single ING CSV row into a TransactionData.
func (p *IngParser) ParseRow(record []string, rowNumber int, importId uuid.UUID) (cashflow.TransactionData, error) {
	if len(p.headerToColumn) == 0 {
		return cashflow.TransactionData{}, fmt.Errorf("header map not initialized")
	}
	// Extract fields
	dateStr := p.value(record, "Date")
	desc := p.value(record, "Name / Description")
	note := p.value(record, "Notifications")
	source := "ING"
	amountStr := p.value(record, "Amount (EUR)")
	directionRaw := p.value(record, "Debit/credit")

	// Card numbers are never kept. This runs for any file with a card number column,
	// so a card export mistaken for the bank format still fails closed.
	if p.hasCardColumn {
		note = redactCardNumbers(note)
		desc = maskCardNumbers(desc)
	}

	dateLayout := "20060102"
	if p.creditCard {
		// "1,160.00": the comma only groups thousands.
		dateLayout = "2006-01-02"
		if !ingCardAmount.MatchString(amountStr) {
			return cashflow.TransactionData{}, fmt.Errorf("invalid amount: %q", amountStr)
		}
		amountStr = strings.ReplaceAll(amountStr, ",", "")
	} else {
		// "692,16": the comma is the decimal separator.
		amountStr = strings.ReplaceAll(amountStr, ",", ".")
	}
	// The whole cleaned value has to be a number, so "3.39abc" or "1.234,56" fails the
	// row instead of storing a prefix of it. A sign is ignored: Debit/credit alone sets
	// the direction.
	if !ingPlainAmount.MatchString(amountStr) {
		return cashflow.TransactionData{}, fmt.Errorf("invalid amount: %q", amountStr)
	}
	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil {
		return cashflow.TransactionData{}, fmt.Errorf("invalid amount: %w", err)
	}

	// Parse direction
	var direction cashflow.CashFlowDirection
	if strings.EqualFold(directionRaw, "Debit") {
		direction = cashflow.CashOut
	} else if strings.EqualFold(directionRaw, "Credit") {
		direction = cashflow.CashIn
	} else {
		return cashflow.TransactionData{}, fmt.Errorf("invalid direction: %s", directionRaw)
	}

	// Parse date
	parsedDate, err := time.Parse(dateLayout, dateStr)
	if err != nil {
		return cashflow.TransactionData{}, fmt.Errorf("invalid date: %w", err)
	}
	price, err := money.NewPrice(math.Abs(amount))
	if err != nil {
		return cashflow.TransactionData{}, fmt.Errorf("invalid amount: %w", err)
	}
	return cashflow.TransactionData{
		Description: desc,
		Note:        note,
		Source:      source,
		Direction:   direction,
		Amount:      price,
		Date:        parsedDate,
		AccountType: p.accountType,
	}, nil
}

// value reads one column of a row, empty when the column is absent. ParseAll never hands
// it a short row — the CSV reader reports that as a field-count error — but ParseRow can
// also be called directly.
func (p *IngParser) value(record []string, key string) string {
	idx, ok := p.headerToColumn[key]
	if !ok || idx >= len(record) {
		return ""
	}
	return strings.TrimSpace(record[idx])
}

var (
	// ingCardAmount is a card export amount: dot decimal, commas only between groups
	// of three digits ("1,234,567.89").
	ingCardAmount = regexp.MustCompile(`^-?(\d{1,3}(,\d{3})+|\d+)(\.\d+)?$`)
	// ingPlainAmount is a cleaned amount ParseFloat may read; it rules out NaN, Inf and
	// exponents, which ParseFloat would accept.
	ingPlainAmount = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	// cardNumberLabel is a "Card number:" label and the digits, stars and spaces after it.
	cardNumberLabel = regexp.MustCompile(`(?i)card\s*number\s*:[\d*\s]*`)
	// unmaskedCardNumber is a run of 13 to 19 digits, optionally grouped by single
	// spaces: the length of a full card number, longer than any amount, date or rate.
	unmaskedCardNumber = regexp.MustCompile(`\b\d(?: ?\d){12,18}\b`)
	doubledSeparator   = regexp.MustCompile(`\s*,(?:\s*,)+\s*`)
	spaceBeforeComma   = regexp.MustCompile(`\s+,`)
	repeatedSpace      = regexp.MustCompile(`\s{2,}`)
)

// redactCardNumbers removes every "Card number: …" label with the number after it,
// masks any full card number left, and tidies the separators the removal leaves
// behind. The rest of the note — transaction date, foreign amount, rate, fee — stays.
func redactCardNumbers(note string) string {
	note = cardNumberLabel.ReplaceAllString(note, " ")
	note = maskCardNumbers(note)
	note = doubledSeparator.ReplaceAllString(note, ", ")
	note = spaceBeforeComma.ReplaceAllString(note, ",")
	note = repeatedSpace.ReplaceAllString(note, " ")
	return strings.Trim(note, " ,")
}

// maskCardNumbers replaces each full card number with a mask that keeps its last four
// digits.
func maskCardNumbers(s string) string {
	return unmaskedCardNumber.ReplaceAllStringFunc(s, func(m string) string {
		digits := strings.ReplaceAll(m, " ", "")
		return "**** " + digits[len(digits)-4:]
	})
}
