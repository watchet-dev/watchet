<script lang="ts">
	// Request headers as key/value rows. Stored values come back masked (S2-API-17); a masked row
	// is sent as is and the hub keeps the stored value (S2-API-3). Its field empties on focus and
	// shows the mask again when nothing was typed. Webhook channels use it too (S15-WH-1), with their
	// own limit and help text.
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import { headerRow, MASK, shownValue, typedValue, type HeaderRow } from './form.js';

	type Props = { rows: HeaderRow[]; error?: string; max?: number; help?: string };
	let { rows = $bindable(), error, max = 20, help }: Props = $props();

	/** The row whose value field has focus. */
	let focused = $state<number | null>(null);
</script>

<Field label={t('sites.form.headers')} optional {error} help={help ?? t('sites.form.headers_hint')}>
	<div class="flex flex-col gap-2">
		{#each rows as row (row.id)}
			{@const shown = shownValue(row, focused === row.id)}
			<div class="flex gap-2">
				<Input
					class="w-2/5 font-mono"
					placeholder={t('sites.form.header_name')}
					aria-label={t('sites.form.header_name')}
					bind:value={row.name}
				/>
				<Input
					class="flex-1 font-mono"
					placeholder={t(row.mask ? 'sites.form.header_keep' : 'sites.form.header_value')}
					aria-label={t('sites.form.header_value')}
					type={shown === MASK ? 'password' : 'text'}
					autocomplete="off"
					bind:value={() => shown, (v: string) => (row.value = typedValue(row, v))}
					onfocus={() => (focused = row.id)}
					onblur={() => (focused = null)}
				/>
				<Button
					variant="ghost"
					size="icon"
					aria-label={t('sites.form.header_remove')}
					onclick={() => (rows = rows.filter((r) => r.id !== row.id))}
				>
					<X />
				</Button>
			</div>
		{/each}
		<Button
			variant="ghost"
			size="sm"
			class="self-start"
			disabled={rows.length >= max}
			onclick={() => (rows = [...rows, headerRow()])}
		>
			<Plus />{t('sites.form.header_add')}
		</Button>
	</div>
</Field>
