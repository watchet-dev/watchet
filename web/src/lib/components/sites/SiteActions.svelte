<script lang="ts">
	// Header actions of a site: Check now, Pause/Resume, Mute, Edit, Delete (developers only).
	import Pause from '@lucide/svelte/icons/pause';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Play from '@lucide/svelte/icons/play';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Site } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import MuteMenu from './MuteMenu.svelte';
	import type { SiteAction } from './list.js';
	import { btn, iconBtn } from './ui.js';

	type Props = {
		site: Site;
		busy: SiteAction | 'mute' | null;
		onaction: (a: SiteAction) => void;
		onmute: (until: number | null) => void;
	};
	let { site, busy, onaction, onmute }: Props = $props();
</script>

<button
	type="button"
	class={btn('secondary', 'lg')}
	disabled={busy != null || site.paused}
	onclick={() => onaction('check')}
>
	<RefreshCw class="size-4 {busy === 'check' ? 'animate-spin' : ''}" />{t('sites.action.check_now')}
</button>
{#if site.paused}
	<button
		type="button"
		class={btn('success', 'lg')}
		disabled={busy != null}
		onclick={() => onaction('resume')}
	>
		<Play class="size-4" />{t('sites.action.resume')}
	</button>
{:else}
	<button
		type="button"
		class={btn('secondary', 'lg')}
		disabled={busy != null}
		onclick={() => onaction('pause')}
	>
		<Pause class="size-4" />{t('sites.action.pause')}
	</button>
{/if}
<MuteMenu mutedUntil={site.muted_until_ms} disabled={busy != null} {onmute} />
<button type="button" class={btn('secondary', 'lg')} onclick={() => onaction('edit')}>
	<Pencil class="size-4" />{t('common.edit')}
</button>
<button
	type="button"
	class={iconBtn('md', 'text-danger hover:text-danger')}
	title={t('common.delete')}
	aria-label={t('common.delete')}
	onclick={() => onaction('delete')}
>
	<Trash2 class="size-4" />
</button>
