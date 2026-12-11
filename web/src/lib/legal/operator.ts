/**
 * Who runs ta11y and the facts the legal pages publish about it. Filled in once here; every
 * legal page reads it. Real content, not a fixture.
 *
 * A value still in [brackets] is a placeholder: while any remains, every legal page shows its
 * draft notice (`legalDraft`).
 */
export const operator = {
	name: '[Operator name]',
	email: '[contact email]',
	/** Null unless the operator chooses to publish a postal address. */
	address: null as string | null,
	country: 'the Netherlands'
} as const;

/** How long logs are kept, as the privacy statement states it. */
export const logRetention = '[log retention period]';

/** The date the legal texts last changed, shown on each page. */
export const legalUpdated = '11 December 2026';

/** Set to true once the texts have been reviewed. */
const reviewed = false;

const isPlaceholder = (value: string | null) => value?.startsWith('[') ?? false;

/** A legal page is a draft until the texts are reviewed and no placeholder is left. */
export const legalDraft =
	!reviewed || [operator.name, operator.email, operator.address, logRetention].some(isPlaceholder);

/** The legal pages, in footer order. Also public: `publicPaths` in `services/auth.ts`. */
export const legalPages = [
	{ href: '/privacy', label: 'Privacy' },
	{ href: '/terms', label: 'Terms' },
	{ href: '/contact', label: 'Contact' }
] as const;
