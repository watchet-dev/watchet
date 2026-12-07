// Badge recipe per DESIGN.md "Status badge": 20 px, caption, 4 px radius, status tint fill, edge
// border, status color text. The stock shadcn names stay: `default` and `secondary` are the
// neutral chip, `destructive` the danger badge.
import { type VariantProps, tv } from 'tailwind-variants';

const neutral = 'border-neutral-edge bg-neutral-tint text-text-tertiary';
const danger = 'border-danger-edge bg-danger-tint text-danger';

export const badgeVariants = tv({
	base: 'inline-flex h-5 w-fit shrink-0 items-center gap-1.5 overflow-hidden rounded-sm border px-1.5 text-xs leading-4 font-medium whitespace-nowrap [&>svg]:pointer-events-none [&>svg]:size-3',
	variants: {
		variant: {
			success: 'border-success-edge bg-success-tint text-success',
			danger,
			warning: 'border-warning-edge bg-warning-tint text-warning',
			info: 'border-info-edge bg-info-tint text-info',
			neutral,
			outline: 'border-border-default bg-transparent text-text-secondary',
			default: neutral,
			secondary: 'border-border-default bg-surface-raised text-text-secondary',
			destructive: danger,
			ghost: 'border-transparent bg-transparent text-text-secondary',
			link: 'border-transparent bg-transparent px-0 text-link hover:underline'
		}
	},
	defaultVariants: { variant: 'default' }
});

export type BadgeVariant = VariantProps<typeof badgeVariants>['variant'];
