<script lang="ts">
	// Header actions of a heartbeat: Pause/Resume, Mute, Edit, Delete (heartbeats.manage only).
	import Pause from '@lucide/svelte/icons/pause';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Play from '@lucide/svelte/icons/play';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import MuteMenu from '#lib/components/common/MuteMenu.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { HeartbeatAction } from './api.js';

	type Props = {
		heartbeat: Heartbeat;
		busy: HeartbeatAction | 'mute' | 'regenerate' | null;
		onaction: (a: HeartbeatAction) => void;
		onmute: (until: number | null) => void;
	};
	let { heartbeat, busy, onaction, onmute }: Props = $props();
</script>

{#if heartbeat.paused}
	<Button variant="outline" disabled={busy != null} onclick={() => onaction('resume')}>
		<Play />{t('heartbeats.action.resume')}
	</Button>
{:else}
	<Button variant="outline" disabled={busy != null} onclick={() => onaction('pause')}>
		<Pause />{t('heartbeats.action.pause')}
	</Button>
{/if}
<MuteMenu mutedUntil={heartbeat.muted_until_ms} disabled={busy != null} {onmute} />
<Button variant="outline" onclick={() => onaction('edit')}>
	<Pencil />{t('common.edit')}
</Button>
<Button
	variant="destructive"
	size="icon"
	title={t('common.delete')}
	aria-label={t('common.delete')}
	onclick={() => onaction('delete')}
>
	<Trash2 />
</Button>
