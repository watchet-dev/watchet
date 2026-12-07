// Status tones of DESIGN.md "Status" as Tailwind classes (dynamic classes stay visible to
// Tailwind), plus a few text and surface tokens. Controls come from ui/ and common/, never from
// class strings.
import { cn } from '#lib/utils.js';

/** `ok` is the older name of `success`; both stay. */
export type Tone = 'success' | 'ok' | 'warning' | 'danger' | 'neutral' | 'info';

export const label = 'mb-1.5 block text-[13px] leading-[18px] font-medium text-text-secondary';

export const card = 'rounded-xl border border-border-subtle bg-surface';

const success = {
	text: 'text-success',
	tint: 'bg-success-tint',
	edge: 'border-success-edge',
	fill: 'bg-success'
};

/** Text, tint, edge and fill classes per tone. */
export const tones: Record<Tone, { text: string; tint: string; edge: string; fill: string }> = {
	success,
	ok: success,
	warning: {
		text: 'text-warning',
		tint: 'bg-warning-tint',
		edge: 'border-warning-edge',
		fill: 'bg-warning'
	},
	danger: {
		text: 'text-danger',
		tint: 'bg-danger-tint',
		edge: 'border-danger-edge',
		fill: 'bg-danger'
	},
	neutral: {
		text: 'text-text-tertiary',
		tint: 'bg-neutral-tint',
		edge: 'border-neutral-edge',
		fill: 'bg-neutral'
	},
	info: { text: 'text-info', tint: 'bg-info-tint', edge: 'border-info-edge', fill: 'bg-info' }
};

/** The same tone without the `ok` alias, for ui variants (badge, callout). */
export const toneVariant = (tone: Tone) => (tone === 'ok' ? 'success' : tone);

/** A tinted square behind a status icon. */
export const toneTile = (tone: Tone) => cn(tones[tone].tint, tones[tone].text);

/** Small uppercase group label (table groups, sheet sections). */
export const overline = 'text-[11px] font-semibold tracking-[0.08em] uppercase';
