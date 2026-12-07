// Class strings for DESIGN.md "Base components", local to this area until shared ui components land.
const base =
	'inline-flex items-center justify-center gap-1.5 rounded-sm text-[13px] font-medium whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40';

export const btn = {
	primary: `${base} h-8 px-3 bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed`,
	secondary: `${base} h-8 px-3 border border-border-default text-text-primary hover:bg-fill-hover hover:border-border-strong`,
	ghost: `${base} h-8 px-3 text-text-secondary hover:bg-fill-hover hover:text-text-primary`,
	danger: `${base} h-8 px-3 border border-danger-edge bg-danger-tint text-danger hover:border-danger`,
	success: `${base} h-8 px-3 border border-success-edge bg-success-tint text-success hover:border-success`,
	link: 'text-link hover:underline disabled:opacity-40',
	sm: 'h-7 px-2.5',
	icon: 'h-7 w-7 px-0'
};

export const input =
	'h-8 w-full rounded-sm border border-border-strong bg-canvas px-2.5 text-sm text-text-primary placeholder:text-text-muted hover:border-border-hover focus:border-focus-ring focus:ring-3 focus:ring-focus-halo focus:outline-none aria-invalid:border-danger';

export const label = 'mb-1.5 block text-[13px] font-medium text-text-secondary';
export const help = 'mt-1.5 text-xs text-text-tertiary';
export const card = 'rounded-xl border border-border-subtle bg-surface';
export const overline = 'text-[11px] font-semibold tracking-[0.08em] uppercase';

export const badge = {
	base: 'inline-flex h-5 items-center gap-1.5 rounded-sm border px-1.5 text-xs font-medium',
	success: 'border-success-edge bg-success-tint text-success',
	danger: 'border-danger-edge bg-danger-tint text-danger',
	warning: 'border-warning-edge bg-warning-tint text-warning',
	info: 'border-info-edge bg-info-tint text-info',
	neutral: 'border-neutral-edge bg-neutral-tint text-text-secondary'
};
