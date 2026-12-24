/** Classes of a sidebar row: a section, "More". */
export const navRow = (on: boolean, collapsed: boolean) => [
	'group relative flex h-[2.375rem] w-full items-center gap-[0.6875rem] rounded-lg px-2.5 text-left font-medium transition-colors',
	collapsed && 'justify-center px-0',
	on
		? 'bg-surface-selected text-text-primary'
		: 'text-text-tertiary hover:bg-fill-hover hover:text-text-primary'
];
