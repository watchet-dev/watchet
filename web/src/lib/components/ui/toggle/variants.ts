// Toggle recipe. `default` is one item of the segmented control (docs/design/app.md): inactive
// text-tertiary, active surface-selected with text-primary; `outline` is a standalone toggle button.
import { type VariantProps, tv } from 'tailwind-variants';

export const toggleVariants = tv({
	base: "inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-sm text-[0.8125rem] font-medium whitespace-nowrap text-text-tertiary transition-colors duration-100 outline-none hover:text-text-primary focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus-ring disabled:pointer-events-none disabled:opacity-40 aria-pressed:bg-surface-selected aria-pressed:text-text-primary data-[state=on]:bg-surface-selected data-[state=on]:text-text-primary [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-3.5",
	variants: {
		variant: {
			default: '',
			outline: 'border border-border-default hover:bg-fill-hover'
		},
		size: {
			default: 'h-6 min-w-6 px-2.5',
			sm: 'h-5 min-w-5 px-2 text-xs',
			lg: 'h-7 min-w-7 px-3'
		}
	},
	defaultVariants: { variant: 'default', size: 'default' }
});

export type ToggleVariant = VariantProps<typeof toggleVariants>['variant'];
export type ToggleSize = VariantProps<typeof toggleVariants>['size'];
export type ToggleVariants = VariantProps<typeof toggleVariants>;
