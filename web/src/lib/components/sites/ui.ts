// Class recipes for the Sites and SSL screens (DESIGN.md "Buttons", "Form controls", "Status").
// Local to this area until the shared ui kit lands; deduplicated later.
import { cn } from '#lib/utils.js';
import type { Tone } from './format.js';

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'success';
type Size = 'sm' | 'md' | 'lg';

const base =
	'inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-sm border font-semibold transition-colors disabled:pointer-events-none disabled:opacity-40 cursor-pointer';
const variants: Record<Variant, string> = {
	primary: 'border-transparent bg-brand-blue text-on-accent hover:brightness-110',
	secondary:
		'border-border-strong bg-transparent text-text-primary hover:border-border-hover hover:bg-fill-hover',
	ghost:
		'border-transparent bg-transparent text-text-secondary hover:bg-fill-hover hover:text-text-primary',
	danger: 'border-danger-edge bg-danger-tint text-danger hover:border-danger',
	success: 'border-success-edge bg-success-tint text-success hover:border-success'
};
const sizes: Record<Size, string> = {
	sm: 'h-7 px-2.5 text-xs',
	md: 'h-8 px-3 text-[13px]',
	lg: 'h-9 px-3.5 text-sm'
};

export const btn = (variant: Variant = 'secondary', size: Size = 'md', extra = '') =>
	cn(base, variants[variant], sizes[size], extra);

/** Square icon button. */
export const iconBtn = (size: Size = 'sm', extra = '') =>
	cn(base, variants.ghost, size === 'sm' ? 'size-7' : 'size-8', extra);

export const input = (invalid = false, extra = '') =>
	cn(
		'h-8 w-full rounded-sm border bg-canvas px-2.5 text-sm text-text-primary placeholder:text-text-muted outline-none transition-colors hover:border-border-hover focus:border-focus-ring focus:ring-3 focus:ring-focus-halo',
		invalid
			? 'border-danger hover:border-danger focus:border-danger focus:ring-danger-halo'
			: 'border-border-strong',
		extra
	);

export const badgeTone: Record<Tone, string> = {
	ok: 'text-success bg-success-tint border-success-edge',
	bad: 'text-danger bg-danger-tint border-danger-edge',
	warn: 'text-warning bg-warning-tint border-warning-edge',
	info: 'text-info bg-info-tint border-info-edge',
	neutral: 'text-text-tertiary bg-neutral-tint border-neutral-edge'
};

export const toneColor: Record<Tone, string> = {
	ok: 'var(--color-success)',
	bad: 'var(--color-danger)',
	warn: 'var(--color-warning)',
	info: 'var(--color-info)',
	neutral: 'var(--color-neutral)'
};

export const card = 'rounded-xl border border-border-subtle bg-surface';
export const th =
	'h-9 border-b border-border-subtle px-3.5 text-left text-xs font-medium whitespace-nowrap text-text-tertiary first:pl-5 last:pr-5';
export const td =
	'h-[54px] border-b border-border-subtle px-3.5 text-[13px] whitespace-nowrap tabular-nums first:pl-5 last:pr-5 group-last:border-b-0';
export const menuItem =
	'flex h-8 cursor-pointer items-center gap-2 rounded-md px-2 text-sm text-text-secondary outline-none data-highlighted:bg-fill-hover data-highlighted:text-text-primary';
export const menuContent =
	'z-50 min-w-44 rounded-lg border border-border-default bg-surface-raised p-1 shadow-xl shadow-black/40';
