// Button recipe per DESIGN.md "Buttons" and "Implementation": `default` is our white primary,
// `outline` our secondary (the stock `secondary` renders the same), `destructive` the danger
// button, `success` its green twin. Kept in a .ts module (not the component's module script) so
// other files import fully typed variants.
import { type VariantProps, tv } from 'tailwind-variants';

const outline =
	'border-border-default bg-transparent text-text-primary hover:border-border-strong hover:bg-fill-hover aria-expanded:bg-fill-hover';

export const buttonVariants = tv({
	base: "inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-sm border border-transparent font-semibold whitespace-nowrap transition-colors duration-100 outline-none select-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:pointer-events-none disabled:opacity-40 aria-disabled:pointer-events-none aria-disabled:opacity-40 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
	variants: {
		variant: {
			default: 'bg-inverse text-on-inverse hover:bg-inverse-hover active:bg-inverse-pressed',
			outline,
			secondary: outline,
			ghost:
				'bg-transparent text-text-secondary hover:bg-fill-hover hover:text-text-primary aria-expanded:bg-fill-hover aria-expanded:text-text-primary',
			destructive: 'border-danger-edge bg-danger-tint text-danger hover:border-danger',
			success: 'border-success-edge bg-success-tint text-success hover:border-success',
			link: 'border-0 font-medium text-link hover:underline'
		},
		size: {
			xs: "h-6 px-2 text-xs [&_svg:not([class*='size-'])]:size-3",
			sm: "h-7 px-2.5 text-xs [&_svg:not([class*='size-'])]:size-3.5",
			default: 'h-8 px-3 text-[0.8125rem]',
			lg: 'h-9 px-3.5 text-sm',
			icon: 'size-8',
			'icon-xs': "size-6 [&_svg:not([class*='size-'])]:size-3",
			'icon-sm': "size-7 [&_svg:not([class*='size-'])]:size-3.5",
			'icon-lg': 'size-9'
		}
	},
	compoundVariants: [{ variant: 'link', class: 'h-auto px-0' }],
	defaultVariants: { variant: 'default', size: 'default' }
});

export type ButtonVariant = VariantProps<typeof buttonVariants>['variant'];
export type ButtonSize = VariantProps<typeof buttonVariants>['size'];
