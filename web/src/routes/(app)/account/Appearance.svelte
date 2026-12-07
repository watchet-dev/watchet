<script lang="ts">
	import * as RadioGroup from '#lib/components/ui/radio-group/index.js';
	// Language (saved to the account) and density (this browser only). Dark only: no theme choice.
	import { t } from '#lib/i18n/index.svelte.js';
	import { prefs, type Density } from '#lib/stores/prefs.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { label } from '#lib/components/common/styles.js';
	import LangSwitch from '#lib/components/layout/LangSwitch.svelte';
	import Section from './Section.svelte';

	let error = $state<unknown>(null);
	const densities: Density[] = ['comfortable', 'compact'];
</script>

<Section title={t('account.appearance.title')}>
	<div class="grid gap-5">
		<div>
			<span class={label}>{t('shell.language')}</span>
			<LangSwitch
				onerror={(e) => {
					error = e;
				}}
			/>
			{#if error}<div class="mt-2"><ErrorState {error} compact /></div>{/if}
		</div>
		<fieldset>
			<legend class={label}>{t('account.appearance.density')}</legend>
			<RadioGroup.Root
				class="flex gap-5"
				bind:value={
					() => prefs.density,
					(v: string) => prefs.setDensity(densities.find((d) => d === v) ?? prefs.density)
				}
			>
				{#each densities as d (d)}
					<label class="flex items-center gap-2 text-sm">
						<RadioGroup.Item value={d} />
						{t(`account.appearance.${d}`)}
					</label>
				{/each}
			</RadioGroup.Root>
			<p class="mt-1.5 text-xs text-text-tertiary">{t('account.appearance.density_help')}</p>
		</fieldset>
	</div>
</Section>
