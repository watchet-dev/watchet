<script lang="ts">
	// Project settings form: sends only the changed fields (PATCH, S4-API-6). The parent re-creates it
	// (keyed by `updated`) when the project changes, so the draft starts from the saved values.
	import { untrack } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import { LEVELS, type ProjectDetail } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Choice from './Choice.svelte';
	import { errText, fieldErr } from './format.js';
	import { lines, projectChanges } from './logic.js';
	import PlatformPicker from './PlatformPicker.svelte';
	import PrivacyFields from './PrivacyFields.svelte';
	import Toggle from './Toggle.svelte';
	import { btn, card, help, input, label } from './ui.js';

	type Props = { slug: string; project: ProjectDetail; onsaved: (p: ProjectDetail) => void };
	let { slug, project, onsaved }: Props = $props();

	const fromProject = (p: ProjectDetail) => ({
		...p,
		origins: p.allowed_origins.join('\n'),
		envs: p.alert_envs.join('\n')
	});
	let draft = $state(untrack(() => fromProject(project)));
	let busy = $state(false);
	let err = $state<unknown>(null);
	let saved = $state(false);

	const body = $derived(
		projectChanges(project, {
			...draft,
			name: draft.name.trim(),
			allowed_origins: lines(draft.origins),
			alert_envs: lines(draft.envs)
		})
	);
	const dirty = $derived(Object.keys(body).length > 0);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		err = null;
		saved = false;
		try {
			onsaved(await api.patch<ProjectDetail>(ws(slug, `/errors/projects/${project.id}`), body));
			saved = true;
		} catch (x) {
			err = x;
		} finally {
			busy = false;
		}
	}
	const num = 'w-32 ' + input;
	const LIMITS = [
		{ key: 'rate_limit_per_min', label: 'errors.field.rate', min: 1, max: 600 },
		{ key: 'retention_d', label: 'errors.field.retention', min: 1, max: 90 },
		{ key: 'storage_budget_mb', label: 'errors.field.budget', min: 10, max: 1024 },
		{ key: 'max_issues', label: 'errors.field.max_issues', min: 10, max: 10000 }
	] as const;
</script>

{#snippet field(id: string, title: string, hint?: string, key?: string)}
	<label class={label} for={id}>{title}</label>
	{#if key && fieldErr(err, key)}<p class="text-xs text-danger">{fieldErr(err, key)}</p>{/if}
	{#if hint}<p class="{help} mt-0 mb-1.5">{hint}</p>{/if}
{/snippet}

<form class="{card} divide-y divide-border-subtle" onsubmit={handleSubmit}>
	<div class="space-y-4 p-5">
		<h2 class="font-semibold">{t('errors.settings.general')}</h2>
		<div>
			{@render field('ps-name', t('errors.field.name'), undefined, 'name')}
			<input id="ps-name" class={input} required maxlength={80} bind:value={draft.name} />
		</div>
		<div>
			<span class={label}>{t('errors.field.platform')}</span>
			<PlatformPicker bind:value={draft.platform} />
		</div>
		<Toggle
			bind:checked={draft.paused}
			label={t('errors.field.paused')}
			help={t('errors.field.paused.help')}
		/>
	</div>
	<div class="grid grid-cols-2 gap-x-8 gap-y-4 p-5">
		<h2 class="col-span-2 font-semibold">{t('errors.settings.ingest')}</h2>
		<div class="col-span-2">
			{@render field(
				'ps-origins',
				t('errors.field.origins'),
				t('errors.field.origins.help'),
				'allowed_origins'
			)}
			<textarea
				id="ps-origins"
				class="{input} h-20 py-2 font-mono text-xs"
				bind:value={draft.origins}></textarea>
		</div>
		{#each LIMITS as f (f.key)}
			<div>
				{@render field(`ps-${f.key}`, t(f.label), t(`${f.label}.help`), f.key)}
				<input
					id="ps-{f.key}"
					type="number"
					min={f.min}
					max={f.max}
					class={num}
					bind:value={draft[f.key]}
				/>
			</div>
		{/each}
	</div>
	<div class="p-5">
		<h2 class="mb-1 font-semibold">{t('errors.settings.privacy')}</h2>
		<PrivacyFields bind:value={draft} />
	</div>
	<div class="space-y-4 p-5">
		<h2 class="font-semibold">{t('errors.settings.alerts')}</h2>
		<div>
			<span class={label}>{t('errors.field.min_level')}</span>
			<Choice
				bind:value={draft.min_alert_level}
				label={t('errors.field.min_level')}
				options={LEVELS.map((l) => ({ value: l, label: t(`errors.level.${l}`) }))}
			/>
		</div>
		<div>
			{@render field(
				'ps-envs',
				t('errors.field.alert_envs'),
				t('errors.field.alert_envs.help'),
				'alert_envs'
			)}
			<textarea id="ps-envs" class="{input} h-20 py-2 font-mono text-xs" bind:value={draft.envs}
			></textarea>
		</div>
	</div>
	<div class="flex items-center justify-end gap-3 px-5 py-3">
		{#if err}<span class="text-sm text-danger">{errText(err)}</span>{/if}
		{#if saved && !dirty}<span class="text-sm text-success">{t('errors.settings.saved')}</span>{/if}
		<button type="submit" class={btn('primary')} disabled={busy || !dirty}>
			{t('common.save')}
		</button>
	</div>
</form>
