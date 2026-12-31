<script lang="ts">
	// Main fields of the add/edit site sheet: the check type, what to check and how often. The type
	// is chosen when the check is added and stays fixed after (S11-API-1).
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import type { KeywordMode, SiteMethod } from '#lib/api/types/sites.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { hasQuerySecret } from '#lib/utils/address.js';
	import { INTERVALS, SITE_TYPES, type SiteForm } from './form.js';
	import ConditionsEditor from './ConditionsEditor.svelte';
	import DnsFields from './DnsFields.svelte';
	import { interval } from './format.js';

	type Props = {
		form: SiteForm;
		errors: Record<string, string>;
		editing: boolean;
		slug: string;
		onfail: (e: unknown) => void;
	};
	let { form = $bindable(), errors = $bindable(), editing, slug, onfail }: Props = $props();
	const http = $derived(form.type === 'http');
	const intervals = $derived(
		INTERVALS.includes(form.interval_s)
			? INTERVALS
			: [...INTERVALS, form.interval_s].sort((a, b) => a - b)
	);
	const METHODS: SiteMethod[] = ['GET', 'HEAD', 'POST'];
	const MODES: KeywordMode[] = ['contains', 'not_contains'];
</script>

<Field
	label={t('sites.form.type')}
	id="site-type"
	help={editing ? t('sites.form.type_fixed') : t(`sites.type.${form.type}_hint`)}
	error={errors.type}
>
	<ToggleGroup.Root
		id="site-type"
		type="single"
		variant="outline"
		size="sm"
		disabled={editing}
		aria-label={t('sites.form.type')}
		bind:value={
			() => form.type,
			(v) => {
				const kind = SITE_TYPES.find((x) => x === v);
				if (kind) form.type = kind;
			}
		}
	>
		{#each SITE_TYPES as kind (kind)}
			<ToggleGroup.Item value={kind}>{t(`sites.type.${kind}`)}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
</Field>

{#if http}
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
	{#if hasQuerySecret(form.url)}
		<Callout tone="warning">{t('sites.form.url_secret')}</Callout>
	{/if}
{:else if form.type === 'dns'}
	<DnsFields bind:form {errors} {slug} {onfail} />
{:else}
	<div class={['grid gap-3', form.type === 'tcp' && 'grid-cols-[1fr_8rem]']}>
		<Field
			label={t('sites.form.host')}
			id="site-host"
			help={t('sites.form.host_hint')}
			error={errors.host}
		>
			<Input
				id="site-host"
				class="font-mono"
				aria-invalid={!!errors.host}
				placeholder={form.type === 'tcp' ? 'db.example.com' : '192.0.2.10'}
				autocomplete="off"
				spellcheck={false}
				bind:value={form.host}
			/>
		</Field>
		{#if form.type === 'tcp'}
			<Field label={t('sites.form.port')} id="site-port" error={errors.port}>
				<NumberInput
					id="site-port"
					aria-invalid={!!errors.port}
					min="1"
					max="65535"
					step="1"
					placeholder="5432"
					bind:value={form.port}
				/>
			</Field>
		{/if}
	</div>
{/if}

<Field
	label={t('sites.form.name')}
	id="site-name"
	optional
	help={form.type === 'dns'
		? t('sites.form.name_hint_dns')
		: http
			? t('sites.form.name_hint')
			: t('sites.form.name_hint_host')}
	error={errors.name}
>
	<Input id="site-name" aria-invalid={!!errors.name} maxlength={80} bind:value={form.name} />
</Field>

<div class={['grid gap-3', http ? 'grid-cols-3' : 'grid-cols-2']}>
	{#if http}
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
	{/if}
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

{#if http}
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
{/if}

{#if http && form.method !== 'HEAD'}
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

{#if http}
	<ConditionsEditor bind:rows={form.conditions} head={form.method === 'HEAD'} bind:errors />
{/if}

{#if http && form.method === 'POST'}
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
