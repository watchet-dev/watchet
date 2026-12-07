// Class strings for the base controls (DESIGN.md "Buttons", "Form controls"), until shared ui
// components land. Kept in one place so the area looks the same everywhere.
import { cn } from '#lib/utils.js';

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'success';
type Size = 'sm' | 'md';

const base =
	'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-sm border font-medium whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40';

const variants: Record<Variant, string> = {
	primary:
		'border-transparent bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed',
	secondary:
		'border-border-default bg-transparent text-text-primary hover:border-border-strong hover:bg-fill-hover',
	ghost:
		'border-transparent bg-transparent text-text-secondary hover:bg-fill-hover hover:text-text-primary',
	danger: 'border-danger-edge bg-danger-tint text-danger hover:border-danger',
	success: 'border-success-edge bg-success-tint text-success hover:border-success'
};

const sizes: Record<Size, string> = {
	sm: 'h-7 px-2.5 text-xs',
	md: 'h-8 px-3 text-sm'
};

export const btn = (variant: Variant = 'secondary', size: Size = 'md', extra = '') =>
	cn(base, variants[variant], sizes[size], extra);

export const input =
	'h-8 w-full rounded-sm border border-border-strong bg-canvas px-2.5 text-sm text-text-primary placeholder:text-text-muted hover:border-border-hover focus:border-focus-ring focus:ring-3 focus:ring-focus-halo focus:outline-none aria-invalid:border-danger aria-invalid:focus:ring-danger-halo';

export const card = 'rounded-xl border border-border-subtle bg-surface';

export const menu =
	'z-50 min-w-40 rounded-lg border border-border-default bg-surface-raised p-1 shadow-lg outline-none';

export const menuItem =
	'flex h-8 cursor-pointer items-center gap-2 rounded-md px-2 text-sm text-text-secondary outline-none select-none data-disabled:pointer-events-none data-disabled:opacity-40 data-highlighted:bg-fill-hover data-highlighted:text-text-primary';

export const label = 'mb-1.5 block text-xs font-medium text-text-secondary';
export const help = 'mt-1.5 text-xs text-text-tertiary';
