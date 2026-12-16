<script lang="ts">
	// Install command with Copy and the one-time warning, then "Waiting for agent…" that flips to
	// "Connected" on the first accepted sample, polled every 3 s. A hub build without a release has no
	// command (S8-HUB-3): only the reason is shown.
	import LoaderCircle from '@lucide/svelte/icons/loader-circle';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Enrollment, Latest } from '#lib/api/types/servers.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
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
		if (connected || !enrollment.install_cmd) return;
		return latest.start();
	});
</script>

{#if !enrollment.install_cmd}
	<Alert.Root>
		<TriangleAlert />
		<Alert.Title>{t('servers.install.unavailable')}</Alert.Title>
	</Alert.Root>
{:else}
	<div class="space-y-4">
		<p class="text-[0.8125rem] text-text-secondary">{t('servers.install.run')}</p>
		<CodeBlock code={cmd} />
		<Alert.Root>
			<TriangleAlert />
			<Alert.Title>
				{t('servers.install.once', { time: clock(enrollment.enroll_expires_ms) })}
			</Alert.Title>
			{#if docker}<Alert.Description>{t('servers.docker.warning')}</Alert.Description>{/if}
		</Alert.Root>
		<div class="flex items-center gap-2 text-[0.8125rem]">
			{#if connected}
				<CircleCheck class="size-4 text-success" />
				<span class="text-success">{t('servers.install.connected')}</span>
			{:else}
				<LoaderCircle class="size-4 animate-spin text-text-tertiary" />
				<span class="text-text-secondary">{t('servers.install.waiting')}</span>
			{/if}
		</div>
	</div>
{/if}
