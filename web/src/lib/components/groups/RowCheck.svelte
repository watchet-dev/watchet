<script lang="ts">
	// The checkbox of a list row; it sits above the row's stretched link.
	import { t } from '#lib/i18n/index.svelte.js';
	import SelectBox from './SelectBox.svelte';
	import type { SelectCtx } from './selection.js';

	type Props = { ctx: SelectCtx; id: string; name: string; disabled?: boolean };
	let { ctx, id, name, disabled = false }: Props = $props();
</script>

{#if !disabled}
	<span class="relative z-10 flex">
		<SelectBox
			state={ctx.has(id) ? 'all' : 'none'}
			label={t('groups.select.row', { name })}
			onchange={() => ctx.toggle(id)}
		/>
	</span>
{/if}
