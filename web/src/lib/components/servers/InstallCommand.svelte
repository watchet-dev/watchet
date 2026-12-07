<script lang="ts">
	// Install command with Copy and the one-time warning, then "Waiting for agent…" that flips to
	// "Connected" on the first accepted sample (stage-3 spec §7), polled every 3 s.
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Enrollment, Latest } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CopyBlock from './CopyBlock.svelte';
	import { clock } from './format.js';

	type Props = { enrollment: Enrollment; docker: boolean; slug: string; serverId: string };
	let { enrollment, docker, slug, serverId }: Props = $props();

	const cmd = $derived(enrollment.install_cmd + (docker ? ' --docker' : ''));
	const latest = poll(
		(signal) => api.get<Latest>(ws(slug, `/servers/${serverId}/latest`), { signal }),
		3000
	);
	const connected = $derived(latest.data?.status === 'online' && latest.data.sample != null);
	$effect(() => {
		if (connected) return;
		return latest.start();
	});
</script>

<div class="space-y-4">
	<p class="text-[13px] text-text-secondary">{t('servers.install.run')}</p>
	<CopyBlock value={cmd} />
	<div
		class="flex gap-2 rounded-lg border border-warning-edge bg-warning-tint px-3 py-2.5 text-[13px]"
	>
		<TriangleAlert class="mt-0.5 size-4 shrink-0 text-warning" />
		<div>
			{t('servers.install.once', { time: clock(enrollment.enroll_expires_ms) })}
			{#if docker}<div class="mt-1 text-text-secondary">{t('servers.docker.warning')}</div>{/if}
		</div>
	</div>
	<div class="flex items-center gap-2 text-[13px]">
		{#if connected}
			<CircleCheck class="size-4 text-success" />
			<span class="text-success">{t('servers.install.connected')}</span>
		{:else}
			<LoaderCircle class="size-4 animate-spin text-text-tertiary motion-reduce:animate-none" />
			<span class="text-text-secondary">{t('servers.install.waiting')}</span>
		{/if}
	</div>
</div>
