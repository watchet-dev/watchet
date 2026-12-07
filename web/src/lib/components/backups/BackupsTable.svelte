<script lang="ts">
	import type { Job, Repo, Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { STRIP, type Group } from './data.js';
	import GroupHeader from './GroupHeader.svelte';
	import JobRow from './JobRow.svelte';
	import SetupGuide from './SetupGuide.svelte';
	import { card } from './ui.js';

	type Props = {
		slug: string;
		groups: Group[];
		runs: Record<string, Run[]>;
		canWrite: boolean;
		onEdit: (job: Job) => void;
		onRepo: (repo: Repo) => void;
		actions: { onChanged: () => void; onNotice: (text: string, ok: boolean) => void };
	};
	let { slug, groups, runs, canWrite, onEdit, onRepo, actions }: Props = $props();
</script>

<div class="{card} overflow-hidden">
	<table class="w-full">
		<thead>
			<tr class="text-left text-[13px] text-text-tertiary">
				<th class="w-10"></th>
				<th class="py-3 pr-4 font-normal">{t('backups.col.database')}</th>
				<th class="pr-4 font-normal">{t('backups.col.runs', { n: STRIP })}</th>
				<th class="pr-4 font-normal">{t('backups.col.last_run')}</th>
				<th class="pr-4 text-right font-normal">{t('backups.col.size')}</th>
				<th class="pr-4 text-right font-normal">{t('backups.col.snapshots')}</th>
				<th class="pr-4 font-normal">{t('backups.col.next')}</th>
				<th class="pr-2 font-normal">{t('backups.col.on')}</th>
				<th class="pr-5"></th>
			</tr>
		</thead>
		<tbody>
			{#each groups as g (g.live ? g.serverId : `repo:${g.repo?.id}`)}
				<GroupHeader
					name={g.serverName}
					live={g.live}
					repo={g.repo}
					onOpen={() => g.repo && onRepo(g.repo)}
				/>
				{#each g.jobs as job (job.id)}
					<JobRow
						{slug}
						{job}
						runs={runs[job.id] ?? []}
						{canWrite}
						{onEdit}
						onChanged={actions.onChanged}
						onNotice={actions.onNotice}
					/>
				{:else}
					{#if g.live}
						<tr class="border-t border-border-subtle">
							<td></td>
							<td colspan="8" class="py-4 pr-5">
								<p class="mb-3 text-sm font-medium text-text-primary">
									{t('backups.empty.server', { server: g.serverName })}
								</p>
								<SetupGuide />
							</td>
						</tr>
					{/if}
				{/each}
			{/each}
		</tbody>
	</table>
</div>
