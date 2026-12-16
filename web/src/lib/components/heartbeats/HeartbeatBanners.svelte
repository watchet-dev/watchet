<script lang="ts">
	// What the heartbeat is waiting for (S10-ST-1..5): paused, the first ping, an open run, or down
	// until the next success.
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import CircleDashed from '@lucide/svelte/icons/circle-dashed';
	import PauseCircle from '@lucide/svelte/icons/circle-pause';
	import Timer from '@lucide/svelte/icons/timer';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime, timeAgo } from '#lib/utils/time.js';

	type Props = { heartbeat: Heartbeat };
	let { heartbeat: h }: Props = $props();
</script>

{#if h.paused}
	<Alert.Root>
		<PauseCircle />
		<Alert.Description>{t('heartbeats.banner.paused')}</Alert.Description>
	</Alert.Root>
{:else}
	{#if h.status === 'down'}
		<Alert.Root variant="destructive">
			<CircleAlert />
			<Alert.Description>
				{t('heartbeats.banner.down', { since: formatDateTime(h.status_since_ms) })}
			</Alert.Description>
		</Alert.Root>
	{:else if h.status === 'new' && h.run_started_ms == null}
		<Alert.Root>
			<CircleDashed />
			<Alert.Description>{t('heartbeats.banner.waiting')}</Alert.Description>
		</Alert.Root>
	{/if}
	{#if h.run_started_ms != null}
		<Alert.Root>
			<Timer />
			<Alert.Description>
				{h.deadline_ms != null && h.status !== 'down'
					? t('heartbeats.banner.running_until', {
							ago: timeAgo(h.run_started_ms),
							deadline: formatDateTime(h.deadline_ms)
						})
					: t('heartbeats.banner.running', { ago: timeAgo(h.run_started_ms) })}
			</Alert.Description>
		</Alert.Root>
	{/if}
{/if}
