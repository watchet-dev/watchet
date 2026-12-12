// Tabs per docs/design/app.md "Tabs": underline style with `line` under the whole row; one tab is
// label-sm text-tertiary, 36 px high, active text-primary with a 2 px brand-blue indicator. The
// stock `variant` names stay accepted; both render the underline style. `tabClass` also styles
// link tabs (`aria-current="page"`).
import { type VariantProps, tv } from 'tailwind-variants';

export const tabsListVariants = tv({
	base: 'flex w-full items-end gap-6 border-b border-line',
	variants: { variant: { default: '', line: '' } },
	defaultVariants: { variant: 'default' }
});

export type TabsListVariant = VariantProps<typeof tabsListVariants>['variant'];

export const tabClass =
	"-mb-px inline-flex h-9 cursor-pointer items-center gap-1.5 border-b-2 border-transparent text-[0.8125rem] font-semibold whitespace-nowrap text-text-tertiary transition-colors duration-100 outline-none hover:text-text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:pointer-events-none disabled:opacity-40 aria-[current=page]:border-brand-blue aria-[current=page]:text-text-primary aria-selected:border-brand-blue aria-selected:text-text-primary data-[state=active]:border-brand-blue data-[state=active]:text-text-primary [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4";
