<script lang="ts">
	// Admin → Settings (stage-0 spec, UI; later stages add rows): URLs, data retention, thresholds,
	// network check and agents, hub backup. Each section saves on its own.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HubSettings } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import BackupList from '#lib/components/admin/BackupList.svelte';
	import SettingsSection from '#lib/components/admin/SettingsSection.svelte';
	import {
		AGENT_FIELDS,
		BACKUP_FIELDS,
		RETENTION_FIELDS,
		THRESHOLD_FIELDS,
		URL_FIELDS,
		type FieldDef
	} from '#lib/components/admin/settingsFields.js';
	import ErrorCallout from '#lib/components/settings/ErrorCallout.svelte';
	import PageHeader from '#lib/components/settings/PageHeader.svelte';
	import Skeleton from '#lib/components/settings/Skeleton.svelte';

	const settings = poll((signal) => api.get<HubSettings>('/settings', { signal }));
	$effect(() => settings.start());

	const sections: { id: string; defs: FieldDef[]; confirm?: boolean }[] = [
		{ id: 'urls', defs: URL_FIELDS, confirm: true },
		{ id: 'retention', defs: RETENTION_FIELDS },
		{ id: 'thresholds', defs: THRESHOLD_FIELDS },
		{ id: 'agents', defs: AGENT_FIELDS },
		{ id: 'backup', defs: BACKUP_FIELDS }
	];
	const visible = $derived(
		sections.filter((s) => s.defs.some((f) => settings.data?.[f.key] !== undefined))
	);

	function handleSaved(s: HubSettings) {
		settings.data = s;
	}
</script>

<div class="max-w-[1200px]">
	<PageHeader title={t('admin.set.title')} description={t('admin.set.subtitle')} />

	{#if settings.loading && !settings.data}
		<div class="max-w-[640px]"><Skeleton rows={6} height="h-14" /></div>
	{:else if settings.error && !settings.data}
		<ErrorCallout error={settings.error} onretry={settings.refresh} />
	{:else if settings.data}
		{@const data = settings.data}
		<div class="flex gap-10">
			<nav class="sticky top-6 w-[200px] shrink-0 self-start" aria-label={t('admin.set.sections')}>
				<ul class="flex flex-col gap-0.5">
					{#each visible as s (s.id)}
						<li>
							<a
								href="#{s.id}"
								class="flex h-8 items-center rounded-md px-2.5 text-sm text-text-tertiary hover:bg-fill-hover hover:text-text-primary"
							>
								{t(`admin.set.s.${s.id}`)}
							</a>
						</li>
					{/each}
				</ul>
			</nav>
			<div class="flex max-w-[640px] min-w-0 flex-1 flex-col">
				{#each visible as s, i (s.id)}
					<section
						id={s.id}
						class="scroll-mt-6 py-8 first:pt-0 {i > 0 ? 'border-t border-line' : ''}"
						aria-labelledby="{s.id}-title"
					>
						<h2 id="{s.id}-title" class="text-base font-semibold tracking-[-0.01em]">
							{t(`admin.set.s.${s.id}`)}
						</h2>
						<p class="mt-1 mb-5 text-[13px] text-text-secondary">{t(`admin.set.s.${s.id}_text`)}</p>
						<SettingsSection
							settings={data}
							defs={s.defs}
							needsConfirm={s.confirm}
							onsaved={handleSaved}
						/>
						{#if s.id === 'backup'}<BackupList />{/if}
					</section>
				{/each}
			</div>
		</div>
	{/if}
</div>
