<script lang="ts">
	// Admin → Settings: URLs, data retention, thresholds,
	// network check and agents, hub backup, the hub's Telegram bot. Each section saves on its own.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HubSettings } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import BackupList from '#lib/components/admin/BackupList.svelte';
	import SettingsSection from '#lib/components/admin/SettingsSection.svelte';
	import TelegramBotSettings from '#lib/components/admin/TelegramBotSettings.svelte';
	import {
		AGENT_FIELDS,
		BACKUP_FIELDS,
		RETENTION_FIELDS,
		THRESHOLD_FIELDS,
		URL_FIELDS,
		type FieldDef
	} from '#lib/components/admin/settingsFields.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';

	const settings = poll((signal) => api.get<HubSettings>('/settings', { signal }));
	$effect(() => settings.start());

	// URLs are long and read as a form; the other sections are short values, shown as rows.
	const sections: {
		id: string;
		defs: FieldDef[];
		confirm?: boolean;
		layout: 'stack' | 'rows';
	}[] = [
		{ id: 'urls', defs: URL_FIELDS, confirm: true, layout: 'stack' },
		{ id: 'retention', defs: RETENTION_FIELDS, layout: 'rows' },
		{ id: 'thresholds', defs: THRESHOLD_FIELDS, layout: 'rows' },
		{ id: 'agents', defs: AGENT_FIELDS, layout: 'rows' },
		{ id: 'backup', defs: BACKUP_FIELDS, layout: 'rows' }
	];
	const visible = $derived(
		sections.filter((s) => s.defs.some((f) => settings.data?.[f.key] !== undefined))
	);

	function handleSaved(s: HubSettings) {
		settings.data = s;
	}
</script>

<div class="max-w-[75rem]">
	<PageHeader title={t('admin.set.title')} subtitle={t('admin.set.subtitle')} />

	{#if settings.loading && !settings.data}
		<div class="max-w-[40rem]"><Skeleton rows={6} height={56} /></div>
	{:else if settings.error && !settings.data}
		<ErrorState error={settings.error} scope="settings" onretry={settings.refresh} />
	{:else if settings.data}
		{@const data = settings.data}
		<div class="flex gap-10">
			<nav
				class="sticky top-6 w-[12.5rem] shrink-0 self-start"
				aria-label={t('admin.set.sections')}
			>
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
					<li>
						<a
							href="#telegram"
							class="flex h-8 items-center rounded-md px-2.5 text-sm text-text-tertiary hover:bg-fill-hover hover:text-text-primary"
						>
							{t('admin.set.s.telegram')}
						</a>
					</li>
				</ul>
			</nav>
			<div class="flex max-w-[44rem] min-w-0 flex-1 flex-col">
				{#each visible as s, i (s.id)}
					<section
						id={s.id}
						class="scroll-mt-6 py-8 first:pt-0 {i > 0 ? 'border-t border-line' : ''}"
						aria-labelledby="{s.id}-title"
					>
						<h2 id="{s.id}-title" class="text-base font-semibold tracking-[-0.01em]">
							{t(`admin.set.s.${s.id}`)}
						</h2>
						<p class="mt-1 mb-5 text-[0.8125rem] text-text-secondary">
							{t(`admin.set.s.${s.id}_text`)}
						</p>
						<SettingsSection
							settings={data}
							defs={s.defs}
							needsConfirm={s.confirm}
							layout={s.layout}
							onsaved={handleSaved}
						/>
						{#if s.id === 'backup'}<BackupList />{/if}
					</section>
				{/each}
				<section
					id="telegram"
					class="scroll-mt-6 border-t border-line py-8"
					aria-labelledby="telegram-title"
				>
					<h2 id="telegram-title" class="text-base font-semibold tracking-[-0.01em]">
						{t('admin.set.s.telegram')}
					</h2>
					<p class="mt-1 mb-5 text-[0.8125rem] text-text-secondary">
						{t('admin.set.s.telegram_text')}
					</p>
					<TelegramBotSettings />
				</section>
			</div>
		</div>
	{/if}
</div>
