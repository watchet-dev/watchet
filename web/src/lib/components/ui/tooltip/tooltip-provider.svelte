<script lang="ts">
	// DESIGN.md "Tooltip": 400 ms open delay, no close delay.
	import { Tooltip as TooltipPrimitive } from 'bits-ui';

	let { delayDuration = 400, ...restProps }: TooltipPrimitive.ProviderProps = $props();
</script>

<TooltipPrimitive.Provider {delayDuration} {...restProps} />
