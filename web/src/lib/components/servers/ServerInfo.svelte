<script lang="ts">
	// What the agent reported about the host (host_info), its capabilities, the token prefix and
	// when the server was added; read-only for every member.
	import type { Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import ChartPanel from './ChartPanel.svelte';
	import { bytes } from './format.js';

	type Props = { server: Server };
	let { server }: Props = $props();

	const h = $derived(server.host_info);
	const facts = $derived([
		{ k: 'hostname', v: h?.hostname, mono: true },
		{ k: 'os', v: h?.os },
		{ k: 'platform', v: h?.platform },
		{ k: 'kernel', v: h?.kernel, mono: true },
		{ k: 'arch', v: h?.arch, mono: true },
		{ k: 'cores', v: h?.cores ? String(h.cores) : '' },
		{ k: 'cpu_model', v: h?.cpu_model, wide: true },
		{ k: 'memory', v: h?.mem_total ? bytes(h.mem_total) : '' },
		{ k: 'tz', v: h?.tz },
		{ k: 'agent', v: server.agent_version, mono: true },
		{ k: 'token', v: server.token_prefix ? `${server.token_prefix}…` : '', mono: true },
		{ k: 'capabilities', v: server.capabilities.join(', '), wide: true },
		{ k: 'created', v: formatDateTime(server.created) }
	]);
</script>

<ChartPanel title={t('servers.info.title')}>
	<dl class="grid grid-cols-2 gap-x-6 gap-y-3">
		{#each facts as f (f.k)}
			<div class={['min-w-0', f.wide && 'col-span-2']}>
				<dt class="text-xs text-text-tertiary">{t(`servers.info.${f.k}`)}</dt>
				<dd class={['mt-0.5 truncate text-[0.8125rem]', f.mono && 'font-mono']} title={f.v || ''}>
					{f.v || '—'}
				</dd>
			</div>
		{/each}
	</dl>
</ChartPanel>
