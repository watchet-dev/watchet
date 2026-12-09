<script lang="ts">
	import type { Job, Repo, Run } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { STRIP, type Group } from './data.js';
	import GroupHeader from './GroupHeader.svelte';
	import JobRow from './JobRow.svelte';
	import SetupGuide from './SetupGuide.svelte';
	import { card } from '#lib/components/common/styles.js';
	import * as Table from '#lib/components/ui/table/index.js';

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
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head class="w-10"></Table.Head>
				<Table.Head>{t('backups.col.database')}</Table.Head>
				<Table.Head>{t('backups.col.runs', { n: STRIP })}</Table.Head>
				<Table.Head>{t('backups.col.last_run')}</Table.Head>
				<Table.Head class="text-right" title={t('backups.col.dump_hint')}>
					{t('backups.col.dump')}
				</Table.Head>
				<Table.Head class="text-right">{t('backups.col.snapshots')}</Table.Head>
				<Table.Head>{t('backups.col.next')}</Table.Head>
				<Table.Head>{t('backups.col.on')}</Table.Head>
				<Table.Head></Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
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
						<Table.Row>
							<Table.Cell></Table.Cell>
							<Table.Cell colspan={8} class="py-5">
								<p class="mb-3 text-sm font-medium text-text-primary">
									{t('backups.empty.server', { server: g.serverName })}
								</p>
								<SetupGuide />
							</Table.Cell>
						</Table.Row>
					{/if}
				{/each}
			{/each}
		</Table.Body>
	</Table.Root>
</div>
