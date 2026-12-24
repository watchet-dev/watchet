import { inputBase } from '#lib/components/ui/input/index.js';

// DESIGN.md "Select" (closed): the input's colors and states. Shared by the Select trigger and a
// trigger that opens a searched list; the chevron turns through `group/select`.
export const selectTriggerClass = `${inputBase} group/select flex cursor-pointer items-center justify-between gap-1.5 pr-2 pl-2.5 text-left whitespace-nowrap select-none data-placeholder:text-text-muted data-[size=default]:h-8 data-[size=sm]:h-7 data-[size=sm]:text-[0.8125rem] *:data-[slot=select-value]:line-clamp-1 *:data-[slot=select-value]:flex *:data-[slot=select-value]:items-center *:data-[slot=select-value]:gap-1.5 data-[state=open]:border-focus-ring data-[state=open]:shadow-[0_0_0_3px_var(--color-focus-halo)] aria-invalid:data-[state=open]:border-danger aria-invalid:data-[state=open]:shadow-[0_0_0_3px_var(--color-danger-halo)] [&_svg]:pointer-events-none [&_svg]:shrink-0`;

export const selectChevronClass =
	'size-4 text-text-tertiary transition-transform duration-200 group-data-[state=open]/select:rotate-180';
