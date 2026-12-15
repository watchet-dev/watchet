<script lang="ts">
	// Header actions of a site: Check now, Pause/Resume, Mute, Edit, Delete (developers only).
	import Pause from '@lucide/svelte/icons/pause';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Play from '@lucide/svelte/icons/play';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Site } from '#lib/api/types/sites.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import MuteMenu from '#lib/components/common/MuteMenu.svelte';
	import type { SiteAction } from './list.js';

	type Props = {
		site: Site;
		busy: SiteAction | 'mute' | null;
		onaction: (a: SiteAction) => void;
		onmute: (until: number | null) => void;
	};
	let { site, busy, onaction, onmute }: Props = $props();
</script>

<Button variant="outline" disabled={busy != null || site.paused} onclick={() => onaction('check')}>
	<RefreshCw class={busy === 'check' ? 'animate-spin' : ''} />{t('sites.action.check_now')}
</Button>
{#if site.paused}
	<Button variant="outline" disabled={busy != null} onclick={() => onaction('resume')}>
		<Play />{t('sites.action.resume')}
	</Button>
{:else}
	<Button variant="outline" disabled={busy != null} onclick={() => onaction('pause')}>
		<Pause />{t('sites.action.pause')}
	</Button>
{/if}
<MuteMenu mutedUntil={site.muted_until_ms} disabled={busy != null} {onmute} />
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
