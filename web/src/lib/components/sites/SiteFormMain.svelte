<script lang="ts">
	// Main fields of the add/edit site sheet: what to check and how often.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import type { KeywordMode, SiteMethod } from '#lib/api/types/sites.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import { INTERVALS, type SiteForm } from './form.js';
	import { interval } from './format.js';

	type Props = { form: SiteForm; errors: Record<string, string> };
	let { form = $bindable(), errors }: Props = $props();
	const intervals = $derived(
		INTERVALS.includes(form.interval_s)
			? INTERVALS
			: [...INTERVALS, form.interval_s].sort((a, b) => a - b)
	);
	const METHODS: SiteMethod[] = ['GET', 'HEAD', 'POST'];
	const MODES: KeywordMode[] = ['contains', 'not_contains'];
</script>

<Field label={t('sites.form.url')} id="site-url" error={errors.url}>
	<Input
		id="site-url"
		class="font-mono"
		aria-invalid={!!errors.url}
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
	help={t('sites.form.name_hint')}
	error={errors.name}
>
	<Input id="site-name" aria-invalid={!!errors.name} maxlength={80} bind:value={form.name} />
</Field>

<div class="grid grid-cols-3 gap-3">
	<Field label={t('sites.form.method')} id="site-method" error={errors.method}>
		<Select.Root
			type="single"
			bind:value={
				() => form.method,
				(v) => {
					const m = METHODS.find((x) => x === v);
					if (m) form.method = m;
				}
			}
		>
			<Select.Trigger id="site-method" class="w-full" aria-invalid={!!errors.method}>
				{form.method}
			</Select.Trigger>
			<Select.Content>
				{#each METHODS as m (m)}<Select.Item value={m} label={m} />{/each}
			</Select.Content>
		</Select.Root>
	</Field>
	<Field label={t('sites.form.interval')} id="site-interval" error={errors.interval_s}>
		<Select.Root
			type="single"
			bind:value={() => String(form.interval_s), (v) => (form.interval_s = Number(v))}
		>
			<Select.Trigger id="site-interval" class="w-full" aria-invalid={!!errors.interval_s}>
				{interval(form.interval_s)}
			</Select.Trigger>
			<Select.Content>
				{#each intervals as s (s)}<Select.Item value={String(s)} label={interval(s)} />{/each}
			</Select.Content>
		</Select.Root>
	</Field>
	<Field label={t('sites.form.timeout')} id="site-timeout" error={errors.timeout_ms}>
		<NumberInput
			id="site-timeout"
			aria-invalid={!!errors.timeout_ms}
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
	help={t('sites.form.expected_status_hint')}
	error={errors.expected_status}
>
	<Input
		id="site-status"
		class="font-mono"
		aria-invalid={!!errors.expected_status}
		bind:value={form.expected_status}
	/>
</Field>

{#if form.method !== 'HEAD'}
	<div class="grid grid-cols-[1fr_10rem] gap-3">
		<Field label={t('sites.form.keyword')} id="site-keyword" optional error={errors.keyword}>
			<Input
				id="site-keyword"
				aria-invalid={!!errors.keyword}
				maxlength={200}
				placeholder={t('sites.form.keyword_placeholder')}
				bind:value={form.keyword}
			/>
		</Field>
		<Field label={t('sites.form.keyword_mode')} id="site-kwmode" error={errors.keyword_mode}>
			<Select.Root
				type="single"
				bind:value={
					() => form.keyword_mode,
					(v) => {
						const m = MODES.find((x) => x === v);
						if (m) form.keyword_mode = m;
					}
				}
			>
				<Select.Trigger id="site-kwmode" class="w-full" aria-invalid={!!errors.keyword_mode}>
					{t(`sites.form.${form.keyword_mode}`)}
				</Select.Trigger>
				<Select.Content>
					{#each MODES as m (m)}<Select.Item value={m} label={t(`sites.form.${m}`)} />{/each}
				</Select.Content>
			</Select.Root>
		</Field>
	</div>
{/if}

{#if form.method === 'POST'}
	<Field label={t('sites.form.body')} id="site-body" optional error={errors.body}>
		<Textarea
			id="site-body"
			class="min-h-20 font-mono"
			aria-invalid={!!errors.body}
			rows={3}
			bind:value={form.body}
		/>
	</Field>
{/if}
