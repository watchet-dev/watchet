// Status tones of DESIGN.md "Status" as Tailwind classes (dynamic classes stay visible to
// Tailwind). `btn`, `input`, `label`, `fieldError` and `card` are kept for existing callers; new
// code uses ui/button, ui/input, common/Field and ui/card.
import { buttonVariants } from '#lib/components/ui/button/index.js';
import { inputClass } from '#lib/components/ui/input/index.js';
import { cn } from '#lib/utils.js';

/** `ok` is the older name of `success`; both stay. */
export type Tone = 'success' | 'ok' | 'warning' | 'danger' | 'neutral' | 'info';

const variants = {
	primary: 'default',
	secondary: 'outline',
	ghost: 'ghost',
	danger: 'destructive',
	success: 'success'
} as const;
const sizes = { sm: 'sm', md: 'default', lg: 'lg', icon: 'icon' } as const;

export function btn(variant: keyof typeof variants = 'secondary', size: keyof typeof sizes = 'md') {
	return buttonVariants({ variant: variants[variant], size: sizes[size] });
}

export const input = inputClass;

export const label = 'mb-1.5 block text-[13px] leading-[18px] font-medium text-text-secondary';

export const fieldError = 'mt-1.5 text-xs text-danger';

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
