/**
 * Fixture-mode stand-in for the import pipeline. It reads the uploaded CSV the way
 * `internal/importer/{cashflow,portfolio}` does — the vendor's headers decide whether the
 * file is its export at all, content decides which rows are new — so running the portal on
 * mocks exercises the behaviour this feature is about instead of returning a
 * hard-coded success. Nothing leaves the browser and nothing is persisted.
 */

import type { ImportResult, ImportType, UnlinkedProduct } from '$lib/api/types';
import { listings } from '$lib/data/fixtures/marketdata';
import { vendors } from '$lib/data/fixtures/vendors';
import { countMockAutoIgnored } from './ignoreRules';

/** How one vendor's export is recognised and when one of its rows counts as failed. */
interface ExportFormat {
	delimiter: string;
	/** The headers the vendor's parser requires before it will read a single row. */
	required: string[];
	/** True for a row the parser would refuse; such a row is counted, not imported. */
	rowFails?: (row: Record<string, string>) => boolean;
	/** The description and note the row lands in the ledger with — what a rule matches on. */
	ledgerText: (row: Record<string, string>) => { description: string; note: string };
}

const isAmount = (raw: string | undefined) => /^-?\d+([.,]\d+)?$/.test((raw ?? '').trim());

/** ING credit card amounts: dot decimal, commas only between groups of three ("1,160.00"). */
const isCardAmount = (raw: string | undefined) =>
	/^-?(\d{1,3}(,\d{3})+|\d+)(\.\d+)?$/.test((raw ?? '').trim());

/** Header names compared the way the ING parser does: case and spaces ignored. */
const hasColumn = (row: Record<string, string>, name: string) =>
	Object.keys(row).some((column) => column.replace(/\s+/g, '').toLowerCase() === name);

/** The ING credit card export: a card number column and no account column. */
const isIngCardExport = (row: Record<string, string>) =>
	hasColumn(row, 'cardnumber') && !hasColumn(row, 'account');

/** Masks a full card number (13–19 digits, optionally space-grouped) to its last four. */
const maskCardNumbers = (text: string) =>
	text.replace(/\b\d(?: ?\d){12,18}\b/g, (match) => `**** ${match.replace(/ /g, '').slice(-4)}`);

/** Drops "Card number: …" from a note and tidies the separators, as the ING parser does. */
const redactCardNumbers = (note: string) =>
	maskCardNumbers(note.replace(/card\s*number\s*:[\d*\s]*/gi, ' '))
		.replace(/\s*,(?:\s*,)+\s*/g, ', ')
		.replace(/\s+,/g, ',')
		.replace(/\s{2,}/g, ' ')
		.replace(/^[\s,]+|[\s,]+$/g, '');

/**
 * The exports per vendor name, after `internal/importer/cashflow/parsers`. N26 is matched
 * on its English headers only; the server also accepts the German ones. DEGIRO rows are
 * never counted as failed, matching its parsers, which skip a row they cannot read.
 */
const exportFormats: Record<string, ExportFormat> = {
	DEGIRO: {
		delimiter: ',',
		required: ['Date', 'Value date', 'Product', 'ISIN', 'Description', 'Change'],
		ledgerText: (row) => ({
			description: row['Description'] ?? '',
			note: row['Product'] ?? ''
		})
	},
	ING: {
		delimiter: ';',
		required: ['Date', 'Name / Description', 'Debit/credit', 'Amount (EUR)'],
		// The credit card export writes 2026-09-30 and 1,160.00; the bank one 20260930 and 692,16.
		rowFails: (row) =>
			(isIngCardExport(row)
				? !/^\d{4}-\d{2}-\d{2}$/.test(row['Date'] ?? '') || !isCardAmount(row['Amount (EUR)'])
				: !/^\d{8}$/.test(row['Date'] ?? '') || !isAmount(row['Amount (EUR)'])) ||
			!['debit', 'credit'].includes((row['Debit/credit'] ?? '').toLowerCase()),
		// A file with a card number column never keeps the number, whichever format it is.
		ledgerText: (row) => {
			const description = row['Name / Description'] ?? '';
			const note = row['Notifications'] ?? '';
			return hasColumn(row, 'cardnumber')
				? { description: maskCardNumbers(description), note: redactCardNumbers(note) }
				: { description, note };
		}
	},
	N26: {
		delimiter: ',',
		required: ['Booking Date', 'Amount (EUR)'],
		rowFails: (row) => !row['Booking Date'] || !isAmount(row['Amount (EUR)']),
		ledgerText: (row) => ({
			description: row['Partner Name'] ?? '',
			note: row['Payment Reference'] ?? ''
		})
	}
};

function formatFor(vendorId: string): ExportFormat {
	const name = vendors.find((vendor) => vendor.id === vendorId)?.name ?? 'DEGIRO';
	return exportFormats[name] ?? exportFormats.DEGIRO;
}

/**
 * Rows already imported in this session, per destination. The real deduplication lives
 * in the database; a module-level set is the fixture equivalent, so re-uploading a
 * file in mock mode reports it as already imported rather than doubling the counts.
 */
const importedRows: Record<ImportType, Set<string>> = {
	cashflow: new Set(),
	portfolio: new Set(),
	eod: new Set()
};

const results = new Map<string, ImportResult>();

/** Number of `getImport` calls a mock import spends in `processing` before finishing. */
const processingPolls = 1;
const pollsLeft = new Map<string, number>();

/** Splits one CSV line, keeping a delimiter inside a quoted cell ("Smith, J") in its cell. */
function splitCsvLine(line: string, delimiter: string): string[] {
	const cells: string[] = [];
	let cell = '';
	let quoted = false;
	for (const char of line) {
		if (char === '"') quoted = !quoted;
		else if (char === delimiter && !quoted) {
			cells.push(cell.trim());
			cell = '';
		} else cell += char;
	}
	cells.push(cell.trim());
	return cells;
}

function emptyResult(importId: string, type: ImportType): ImportResult {
	const now = new Date().toISOString();
	return {
		import_id: importId,
		type,
		status: 'pending',
		reason: '',
		total_rows: 0,
		imported: 0,
		duplicates: 0,
		failed: 0,
		auto_ignored: 0,
		created_at: now,
		updated_at: now,
		unlinked_products: []
	};
}

/** Exact identity, matching `marketdata.Queries.ListingByIdentity`: ISIN, else symbol. */
function hasListing(isin: string, symbol: string): boolean {
	if (isin) return listings.some((listing) => listing.isin === isin);
	if (symbol) return listings.some((listing) => listing.symbol === symbol);
	return false;
}

function collectUnlinkedProducts(rows: Record<string, string>[]): UnlinkedProduct[] {
	const products = new Map<string, UnlinkedProduct>();
	for (const row of rows) {
		const isin = row['ISIN'] ?? '';
		const name = row['Product'] ?? '';
		if (!isin && !name) continue;
		if (hasListing(isin, '')) continue;
		const key = isin || name;
		const existing = products.get(key);
		if (existing) {
			existing.transactions += 1;
			continue;
		}
		products.set(key, { name, isin: isin || null, symbol: null, transactions: 1 });
	}
	return [...products.values()];
}

/**
 * Reads the upload and stores the outcome the next `getImport` will report. The counts
 * are the file's own; only the lifecycle is simulated.
 */
export async function registerMockImport(
	importId: string,
	type: ImportType,
	file: File,
	vendorId: string
): Promise<void> {
	const result = emptyResult(importId, type);
	results.set(importId, result);
	pollsLeft.set(importId, processingPolls);

	const format = formatFor(vendorId);
	const lines = (await file.text())
		.replace(/^\uFEFF/, '')
		.split('\n')
		.map((line) => line.trim())
		.filter((line) => line !== '');

	// N26 exports with either delimiter, so the header line decides.
	const delimiter =
		format === exportFormats.N26 && lines[0]?.includes(';') ? ';' : format.delimiter;
	const header = lines.length > 0 ? splitCsvLine(lines[0], delimiter) : [];
	const missing = format.required.filter((column) => !header.includes(column));
	if (missing.length > 0) {
		result.status = 'failed';
		result.reason = 'file_not_recognised';
		return;
	}

	const seen = importedRows[type];
	const rows: Record<string, string>[] = [];
	/** The subset this upload actually inserted, which is all an ignore rule may see. */
	const newRows: Record<string, string>[] = [];
	// Two identical rows inside one file are two transactions, so the occurrence count
	// is part of the key — exactly what DedupSequencer does on the server.
	const occurrences = new Map<string, number>();

	for (const line of lines.slice(1)) {
		const cells = splitCsvLine(line, delimiter);
		const row: Record<string, string> = {};
		header.forEach((column, index) => {
			row[column] = cells[index] ?? '';
		});

		if (format.rowFails?.(row)) {
			result.total_rows += 1;
			result.failed += 1;
			continue;
		}
		rows.push(row);

		const content = header.map((column) => row[column]).join('');
		const occurrence = (occurrences.get(content) ?? 0) + 1;
		occurrences.set(content, occurrence);
		const key = `${content}${occurrence}`;

		result.total_rows += 1;
		if (seen.has(key)) {
			result.duplicates += 1;
			continue;
		}
		seen.add(key);
		newRows.push(row);
		result.imported += 1;
	}

	result.status = 'completed';
	if (type === 'portfolio') {
		result.unlinked_products = collectUnlinkedProducts(rows);
	}
	if (type === 'cashflow') {
		// Only rows this upload actually brought in are offered to the rules, the same as
		// on the server: a duplicate keeps the import it first arrived with.
		result.auto_ignored = countMockAutoIgnored(newRows.map(format.ledgerText));
	}
}

/**
 * Returns the stored outcome, reporting `processing` on the first poll so the caller's
 * activity trail has something to show before the result lands.
 */
export function resolveMockImport(importId: string): ImportResult | null {
	const result = results.get(importId);
	if (!result) return null;

	const remaining = pollsLeft.get(importId) ?? 0;
	if (remaining > 0) {
		pollsLeft.set(importId, remaining - 1);
		return { ...result, status: 'processing', unlinked_products: [] };
	}
	return result;
}
