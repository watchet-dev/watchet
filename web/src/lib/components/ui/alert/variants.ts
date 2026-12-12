// Callout recipe per DESIGN.md "Surfaces": status tint fill, edge border, 8 px radius, 12x16 px
// padding, 16 px status icon, body-sm text in text-primary. The stock `default` and `destructive`
// names stay as aliases of `neutral` and `danger`.
import { type VariantProps, tv } from 'tailwind-variants';

const neutral = 'border-neutral-edge bg-neutral-tint [&>svg]:text-text-tertiary';
const danger = 'border-danger-edge bg-danger-tint [&>svg]:text-danger';

export const alertVariants = tv({
	base: 'flex w-full items-start gap-3 rounded-lg border px-4 py-3 text-left text-[0.8125rem] leading-5 text-text-primary [&>svg]:mt-0.5 [&>svg]:size-4 [&>svg]:shrink-0',
	variants: {
		variant: {
			info: 'border-info-edge bg-info-tint [&>svg]:text-info',
			success: 'border-success-edge bg-success-tint [&>svg]:text-success',
			warning: 'border-warning-edge bg-warning-tint [&>svg]:text-warning',
			danger,
			neutral,
			default: neutral,
			destructive: danger
		}
	},
	defaultVariants: { variant: 'default' }
});

export type AlertVariant = VariantProps<typeof alertVariants>['variant'];
