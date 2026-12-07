<script lang="ts">
	// Tabs between the Sites list and SSL certificates (mockup L "Sites").
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		slug: string;
		active: 'sites' | 'ssl';
		sites?: number;
		certs?: number;
		warn?: boolean;
	};
	let { slug, active, sites, certs, warn = false }: Props = $props();
	const tab = (on: boolean) =>
		cn(
			'-mb-px flex h-10 items-center gap-2 border-b-2 text-sm font-medium',
			on
				? 'border-brand-blue text-text-primary'
				: 'border-transparent text-text-tertiary hover:text-text-primary'
		);
</script>

<nav class="mb-5 flex gap-6 border-b border-line">
	<a
		href={ws(slug, '/sites')}
		class={tab(active === 'sites')}
		aria-current={active === 'sites' ? 'page' : undefined}
	>
		{t('sites.tab.uptime')}
		{#if sites != null}<i class="font-mono text-[11px] text-text-muted not-italic">{sites}</i>{/if}
	</a>
	<a
		href={ws(slug, '/ssl')}
		class={tab(active === 'ssl')}
		aria-current={active === 'ssl' ? 'page' : undefined}
	>
		{t('sites.tab.ssl')}
		{#if certs != null}<i class="font-mono text-[11px] text-text-muted not-italic">{certs}</i>{/if}
		{#if warn}<span
				role="img"
				class="size-1.5 rounded-full bg-warning"
				aria-label={t('sites.tab.ssl_warn')}
			></span>{/if}
	</a>
</nav>
