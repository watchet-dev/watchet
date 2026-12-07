<script lang="ts">
	import Database from '@lucide/svelte/icons/database';
	import { ws } from '#lib/api/http.js';
	import type { BackupsTile } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import ModuleCard from './ModuleCard.svelte';
	import { backupsState } from './summary.js';

	type Props = { backups: BackupsTile; slug: string };
	let { backups: b, slug }: Props = $props();

	const headline = $derived(
		b.jobs === 0
			? t('overview.backups.none')
			: b.failed
				? tn('overview.backups.failed', b.failed)
				: b.missed
					? tn('overview.backups.missed', b.missed)
					: t('overview.backups.all', { n: b.jobs })
	);
</script>

<ModuleCard
	icon={Database}
	title={t('nav.backups')}
	href={ws(slug, '/backups')}
	state={backupsState(b)}
	{headline}
	sub={b.running ? tn('overview.backups.running', b.running) : undefined}
/>
