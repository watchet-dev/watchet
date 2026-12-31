<script lang="ts">
	// Project settings form: sends only the changed fields (PATCH, S4-API-6). When the project changes under the open
	// form (a mute, another member's save), the fields the user changed keep their input and the others follow it.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import { untrack } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import { LEVELS, type ProjectDetail } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { fieldErr } from './format.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { lines, projectChanges, rebaseDraft } from './logic.js';
	import PlatformPicker from './PlatformPicker.svelte';
	import PrivacyFields from './PrivacyFields.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { card, label } from '#lib/components/common/styles.js';

	type Props = { slug: string; project: ProjectDetail; onsaved: (p: ProjectDetail) => void };
	let { slug, project, onsaved }: Props = $props();

	const fromProject = (p: ProjectDetail) => ({
		...p,
		origins: p.allowed_origins.join('\n'),
		envs: p.alert_envs.join('\n')
	});
	/** The saved values the draft is compared with. */
	let base = $state.raw(untrack(() => fromProject(project)));
	let draft = $state(untrack(() => fromProject(project)));
	$effect(() => {
		const next = fromProject(project);
		untrack(() => rebase(base, next));
	});
	function rebase(from: typeof base, next: typeof base) {
		draft = rebaseDraft(from, draft, next);
		base = next;
	}
	let busy = $state(false);
	let err = $state<unknown>(null);
	let saved = $state(false);

	const body = $derived(
		projectChanges(base, {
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
		const sent = $state.snapshot(draft);
		try {
			const p = await api.patch<ProjectDetail>(ws(slug, `/errors/projects/${project.id}`), body);
			// The hub may have tidied what was sent; only input since then stays.
			rebase(sent, fromProject(p));
			onsaved(p);
			saved = true;
		} catch (x) {
			err = x;
		} finally {
			busy = false;
		}
	}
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
	{#if hint}<p class="mt-0 mb-1.5 text-xs text-text-tertiary">{hint}</p>{/if}
{/snippet}

<form class="{card} divide-y divide-border-subtle" onsubmit={handleSubmit}>
	<div class="space-y-4 p-5">
		<h2 class="font-semibold">{t('errors.settings.general')}</h2>
		<div>
			{@render field('ps-name', t('errors.field.name'), undefined, 'name')}
			<Input id="ps-name" required maxlength={80} bind:value={draft.name} />
		</div>
		<div>
			<span class={label}>{t('errors.field.platform')}</span>
			<PlatformPicker bind:value={draft.platform} />
		</div>
		<SwitchField
			bind:checked={draft.paused}
			label={t('errors.field.paused')}
			hint={t('errors.field.paused.help')}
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
			<Textarea id="ps-origins" class="font-mono text-xs" bind:value={draft.origins}></Textarea>
		</div>
		{#each LIMITS as f (f.key)}
			<div>
				{@render field(`ps-${f.key}`, t(f.label), t(`${f.label}.help`), f.key)}
				<NumberInput
					id="ps-{f.key}"
					min={f.min}
					max={f.max}
					class="w-32"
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
			<Segmented
				items={LEVELS.map((l) => ({ id: l, label: t(`errors.level.${l}`) }))}
				bind:value={
					() => draft.min_alert_level,
					(x: string) =>
						(draft.min_alert_level = LEVELS.find((l) => l === x) ?? draft.min_alert_level)
				}
				label={t('errors.field.min_level')}
			/>
		</div>
		<div>
			{@render field(
				'ps-envs',
				t('errors.field.alert_envs'),
				t('errors.field.alert_envs.help'),
				'alert_envs'
			)}
			<Textarea id="ps-envs" class="font-mono text-xs" bind:value={draft.envs}></Textarea>
		</div>
	</div>
	<div class="flex items-center justify-end gap-3 px-5 py-3">
		{#if err}<span class="text-sm text-danger">{errorMessage(err, 'errors')}</span>{/if}
		{#if saved && !dirty}<span class="text-sm text-success">{t('errors.settings.saved')}</span>{/if}
		<Button type="submit" disabled={busy || !dirty}>
			{t('common.save')}
		</Button>
	</div>
</form>
