<script lang="ts">
	// Main fields of the add/edit site sheet: what to check and how often.
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from './Field.svelte';
	import { INTERVALS, type SiteForm } from './form.js';
	import { interval } from './format.js';
	import { input } from './ui.js';

	type Props = { form: SiteForm; errors: Record<string, string> };
	let { form = $bindable(), errors }: Props = $props();
	const intervals = $derived(
		INTERVALS.includes(form.interval_s)
			? INTERVALS
			: [...INTERVALS, form.interval_s].sort((a, b) => a - b)
	);
</script>

<Field label={t('sites.form.url')} id="site-url" error={errors.url}>
	<input
		id="site-url"
		class={input(!!errors.url, 'font-mono text-[13px]')}
		type="url"
		placeholder="https://example.com/health"
		autocomplete="off"
		bind:value={form.url}
	/>
</Field>

<Field
	label={t('sites.form.name')}
	id="site-name"
	optional
	hint={t('sites.form.name_hint')}
	error={errors.name}
>
	<input id="site-name" class={input(!!errors.name)} maxlength="80" bind:value={form.name} />
</Field>

<div class="grid grid-cols-3 gap-3">
	<Field label={t('sites.form.method')} id="site-method" error={errors.method}>
		<select id="site-method" class={input(!!errors.method)} bind:value={form.method}>
			<option value="GET">GET</option>
			<option value="HEAD">HEAD</option>
			<option value="POST">POST</option>
		</select>
	</Field>
	<Field label={t('sites.form.interval')} id="site-interval" error={errors.interval_s}>
		<select id="site-interval" class={input(!!errors.interval_s)} bind:value={form.interval_s}>
			{#each intervals as s (s)}<option value={s}>{interval(s)}</option>{/each}
		</select>
	</Field>
	<Field label={t('sites.form.timeout')} id="site-timeout" error={errors.timeout_ms}>
		<input
			id="site-timeout"
			class={input(!!errors.timeout_ms)}
			type="number"
			min="1"
			max="60"
			step="1"
			bind:value={form.timeout_s}
		/>
	</Field>
</div>

<Field
	label={t('sites.form.expected_status')}
	id="site-status"
	hint={t('sites.form.expected_status_hint')}
	error={errors.expected_status}
>
	<input
		id="site-status"
		class={input(!!errors.expected_status, 'font-mono text-[13px]')}
		bind:value={form.expected_status}
	/>
</Field>

{#if form.method !== 'HEAD'}
	<div class="grid grid-cols-[1fr_160px] gap-3">
		<Field label={t('sites.form.keyword')} id="site-keyword" optional error={errors.keyword}>
			<input
				id="site-keyword"
				class={input(!!errors.keyword)}
				maxlength="200"
				placeholder={t('sites.form.keyword_placeholder')}
				bind:value={form.keyword}
			/>
		</Field>
		<Field label={t('sites.form.keyword_mode')} id="site-kwmode" error={errors.keyword_mode}>
			<select id="site-kwmode" class={input(!!errors.keyword_mode)} bind:value={form.keyword_mode}>
				<option value="contains">{t('sites.form.contains')}</option>
				<option value="not_contains">{t('sites.form.not_contains')}</option>
			</select>
		</Field>
	</div>
{/if}

{#if form.method === 'POST'}
	<Field label={t('sites.form.body')} id="site-body" optional error={errors.body}>
		<textarea
			id="site-body"
			class={input(!!errors.body, 'h-auto min-h-20 resize-y py-2 font-mono text-[13px]')}
			rows="3"
			bind:value={form.body}></textarea>
	</Field>
{/if}
