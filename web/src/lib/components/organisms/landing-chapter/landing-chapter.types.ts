/** One numbered callout: a marker placed on the screenshot and its explanation below it. */
export type LandingNote = {
	/** Marker position over the wide screenshot, as CSS percentages of its width and height. */
	x: string;
	y: string;
	title: string;
	body: string;
};

/** A capture of the app, wide for desktop and narrow for phones, of the same page. */
/** Pixel dimensions of a capture, so the page reserves its space before it loads. */
export type LandingImageSize = { width: number; height: number };

export type LandingScreenshot = {
	wide: string;
	wideSize: LandingImageSize;
	narrow: string;
	narrowSize: LandingImageSize;
	alt: string;
	caption: string;
};
