<script lang="ts">
	// Never-connected server (stage-1 B.2 "Lost enroll response"): the code is shown only once, so
	// the card offers "New install command", which is rotate-token.
	import KeyRound from '@lucide/svelte/icons/key-round';
	import type { Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { clock } from './format.js';
	import { btn, card } from './ui.js';

	type Props = { server: Server; canWrite: boolean; onrotate: () => void };
	let { server, canWrite, onrotate }: Props = $props();
	const pending = $derived(
		server.enroll_pending &&
			server.enroll_expires_ms != null &&
			server.enroll_expires_ms > Date.now()
	);
</script>

<div class="{card} flex items-center gap-4 px-5 py-4">
	<div class="flex-1">
		<div class="text-[15px] font-semibold">{t('servers.install.title')}</div>
		<p class="mt-0.5 text-[13px] text-text-secondary">
			{pending && server.enroll_expires_ms
				? t('servers.install.pending', { time: clock(server.enroll_expires_ms) })
				: t('servers.install.expired')}
		</p>
	</div>
	{#if canWrite}
		<button class={btn.secondary} onclick={onrotate}>
			<KeyRound class="size-4" />{t('servers.install.new')}
		</button>
	{/if}
</div>
