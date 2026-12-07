// Class strings for the controls of the servers screens (DESIGN.md "Buttons", "Form controls"):
// 32 px high, 4 px radius. Shared primitives replace these when the ui kit lands.
const base =
	'inline-flex h-8 items-center justify-center gap-1.5 rounded-sm px-3 text-[13px] font-semibold whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-50';

export const btn = {
	primary: `${base} bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed`,
	accent: `${base} bg-brand-blue text-on-accent hover:brightness-110`,
	secondary: `${base} border border-border-strong text-text-primary hover:bg-fill-hover hover:border-border-hover`,
	ghost: `${base} text-text-secondary hover:bg-fill-hover hover:text-text-primary`,
	danger: `${base} bg-danger text-on-inverse hover:brightness-110`,
	icon: 'inline-flex size-8 items-center justify-center rounded-sm border border-border-strong text-text-secondary hover:bg-fill-hover hover:text-text-primary'
};

export const input =
	'h-8 w-full rounded-sm border border-input bg-transparent px-2.5 text-[13px] text-text-primary placeholder:text-text-muted focus-visible:border-focus-ring focus-visible:outline-none aria-invalid:border-danger';

export const card = 'rounded-xl border border-border-subtle bg-surface';

export const label = 'text-[13px] font-medium text-text-secondary';

/** Columns of the server list: dot, server, CPU, memory, disk, load, CPU 1 h, up, agent. */
export const rowGrid =
	'grid-cols-[8px_minmax(0,1fr)_112px_112px_112px_44px_120px_44px_96px] gap-x-6';
