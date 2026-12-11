import { tagSources, type TagSource } from '$lib/api/types';
import { purposeLabel } from '$lib/api/wealthgoal';

/**
 * The Purpose header filter. `none` is what the wire calls the empty purpose, so the option
 * value is the query value and nothing has to be translated in the page.
 */
export const purposeFilterOptions = [
	{ value: 'income', label: purposeLabel.income },
	{ value: 'wealth', label: purposeLabel.wealth },
	{ value: 'none', label: 'No purpose' }
];

const tagSourceFilterLabel: Record<TagSource, string> = {
	user: 'You',
	connector: 'A connected app'
};

/** The "Tagged by" header filter [039]: tags set in the app, or by a connected AI app. */
export const tagSourceFilterOptions = tagSources.map((value) => ({
	value,
	label: tagSourceFilterLabel[value]
}));
