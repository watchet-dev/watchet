<script lang="ts">
	// An IANA time zone with the browser's list of names to pick from.
	import { Input } from '#lib/components/ui/input/index.js';

	type Props = { id: string; value: string; invalid?: boolean };
	let { id, value = $bindable(), invalid = false }: Props = $props();
	const zones = Intl.supportedValuesOf('timeZone');
</script>

<Input {id} list="{id}-list" autocomplete="off" maxlength={64} aria-invalid={invalid} bind:value />
<datalist id="{id}-list">
	{#each zones as z (z)}<option value={z}></option>{/each}
</datalist>
