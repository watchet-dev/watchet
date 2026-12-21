<script lang="ts">
	// The checkbox of a row, a section or a list; `some` shows the indeterminate dash.
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import type { BoxState } from './selection.js';

	type Props = { state: BoxState; label: string; onchange: (on: boolean) => void };
	let { state, label, onchange }: Props = $props();
</script>

<Checkbox
	checked={state === 'all'}
	indeterminate={state === 'some'}
	aria-label={label}
	onCheckedChange={(v: boolean) => onchange(v)}
/>
