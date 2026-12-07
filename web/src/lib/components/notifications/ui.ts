// Form control classes of DESIGN.md "Form controls", until shared ui/input and ui/select land.
export const inputCls =
	'h-8 w-full rounded-sm border border-border-strong bg-canvas px-2.5 text-sm text-text-primary placeholder:text-text-muted hover:border-border-hover focus-visible:border-focus-ring focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-focus-halo aria-invalid:border-danger aria-invalid:focus-visible:ring-danger-halo disabled:opacity-40';

export const selectCls = `${inputCls} appearance-none bg-[url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='16' height='16' fill='none' stroke='%239d9f9d' stroke-width='2' viewBox='0 0 24 24'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E")] bg-[right_8px_center] bg-no-repeat pr-8`;

export const thCls = 'h-9 px-4 text-left text-xs font-medium text-text-tertiary';
export const tdCls = 'px-4 py-2.5 text-[13px] leading-5';
