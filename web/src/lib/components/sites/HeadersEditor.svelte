<script lang="ts">
	// Request headers as key/value rows. Stored values come back masked (S2-API-17); a masked row
	// is sent as is and the hub keeps the stored value (S2-API-3).
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from './Field.svelte';
	import { headerRow, MASK, type HeaderRow } from './form.js';
	import { btn, iconBtn, input } from './ui.js';

	type Props = { rows: HeaderRow[]; error?: string };
	let { rows = $bindable(), error }: Props = $props();
</script>

<Field label={t('sites.form.headers')} optional {error} hint={t('sites.form.headers_hint')}>
	<div class="flex flex-col gap-2">
		{#each rows as row (row.id)}
			<div class="flex gap-2">
				<input
					class={input(false, 'w-2/5 font-mono text-[13px]')}
					placeholder={t('sites.form.header_name')}
					aria-label={t('sites.form.header_name')}
					bind:value={row.name}
				/>
				<input
					class={input(false, 'flex-1 font-mono text-[13px]')}
					placeholder={t('sites.form.header_value')}
					aria-label={t('sites.form.header_value')}
					type={row.value === MASK ? 'password' : 'text'}
					autocomplete="off"
					bind:value={row.value}
					onfocus={() => {
						if (row.value === MASK) row.value = '';
					}}
				/>
				<button
					type="button"
					class={iconBtn('md')}
					aria-label={t('sites.form.header_remove')}
					onclick={() => (rows = rows.filter((r) => r.id !== row.id))}
				>
					<X class="size-4" />
				</button>
			</div>
		{/each}
		<button
			type="button"
			class={btn('ghost', 'sm', 'self-start')}
			disabled={rows.length >= 20}
			onclick={() => (rows = [...rows, headerRow()])}
		>
			<Plus class="size-3.5" />{t('sites.form.header_add')}
		</button>
	</div>
</Field>
