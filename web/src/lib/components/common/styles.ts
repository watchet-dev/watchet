// Class strings for buttons and form controls (DESIGN.md "Buttons", "Form controls"), for screens that
// use plain elements until the shadcn ui components land.
import { cn } from '#lib/utils.js';

export type Tone = 'ok' | 'warning' | 'danger' | 'neutral' | 'info';

const variants = {
	primary: 'bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed',
	secondary:
		'border border-border-default text-text-primary hover:bg-fill-hover hover:border-border-strong',
	ghost: 'text-text-secondary hover:bg-fill-hover hover:text-text-primary',
	danger: 'bg-danger-tint border border-danger-edge text-danger hover:border-danger',
	success: 'bg-success-tint border border-success-edge text-success hover:border-success'
};
const sizes = {
	sm: 'h-7 px-2.5 text-xs',
	md: 'h-8 px-3 text-[13px]',
	lg: 'h-9 px-3.5 text-sm',
	icon: 'size-8 justify-center'
};

export function btn(variant: keyof typeof variants = 'secondary', size: keyof typeof sizes = 'md') {
	return cn(
		'inline-flex shrink-0 items-center gap-1.5 rounded-sm font-semibold whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40',
		variants[variant],
		sizes[size]
	);
}

export const input =
	'h-8 w-full rounded-sm border border-border-strong bg-canvas px-2.5 text-sm text-text-primary placeholder:text-text-muted hover:border-border-hover focus-visible:border-focus-ring focus-visible:shadow-[0_0_0_3px_var(--color-focus-halo)] focus-visible:outline-none aria-invalid:border-danger aria-invalid:focus-visible:shadow-[0_0_0_3px_var(--color-danger-halo)] disabled:opacity-40';

export const label = 'mb-1.5 block text-[13px] font-semibold text-text-secondary';

export const fieldError = 'mt-1.5 text-xs text-danger';

export const card = 'rounded-xl border border-border-subtle bg-surface';

/** Text, tint, edge and fill classes per tone. */
export const tones: Record<Tone, { text: string; tint: string; edge: string; fill: string }> = {
	ok: {
		text: 'text-success',
		tint: 'bg-success-tint',
		edge: 'border-success-edge',
		fill: 'bg-success'
	},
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
