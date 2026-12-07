// Shares the group's look with its items (a plain .ts module so items import it fully typed).
import { getContext, setContext } from 'svelte';
import type { ToggleSize, ToggleVariant } from '#lib/components/ui/toggle/index.js';

export type ToggleGroupContext = {
	variant: ToggleVariant;
	size: ToggleSize;
	spacing: number;
	orientation: 'horizontal' | 'vertical';
};

const KEY = Symbol('toggle-group');

export function setToggleGroupCtx(ctx: ToggleGroupContext) {
	setContext(KEY, ctx);
}

export function getToggleGroupCtx(): ToggleGroupContext {
	return (
		getContext<ToggleGroupContext | undefined>(KEY) ?? {
			variant: 'default',
			size: 'default',
			spacing: 0,
			orientation: 'horizontal'
		}
	);
}
