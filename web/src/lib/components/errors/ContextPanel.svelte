<script lang="ts">
	// Request, user, runtime contexts and tags of the event on screen. Values are already scrubbed by
	// the hub (spec 4.5).
	import type { EventDetail } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { card } from '#lib/components/common/styles.js';

	type Props = { detail: EventDetail };
	let { detail }: Props = $props();

	const nv = (o?: { name?: string; version?: string }) =>
		o?.name ? [o.name, o.version].filter(Boolean).join(' ') : '';
	const rows = $derived.by(() => {
		const all: [string, string | undefined][] = [
			[
				'request',
				detail.request?.method && detail.request.url
					? `${detail.request.method} ${detail.request.url}`
					: detail.request?.url
			],
			['user_id', detail.user?.id],
			['username', detail.user?.username],
			['email', detail.user?.email],
			['ip', detail.user?.ip_address],
			['browser', nv(detail.contexts?.browser)],
			['os', nv(detail.contexts?.os)],
			['runtime', nv(detail.contexts?.runtime)],
			[
				'device',
				[detail.contexts?.device?.family, detail.contexts?.device?.model].filter(Boolean).join(' ')
			],
			['app', nv(detail.contexts?.app)],
			['transaction', detail.transaction],
			['trace', detail.contexts?.trace_id],
			['sdk', nv(detail.sdk)]
		];
		return all.filter((r): r is [string, string] => !!r[1]);
	});
	const headers = $derived(Object.entries(detail.request?.headers ?? {}));
</script>

<section class="{card} space-y-4 p-5">
	<h2 class="font-semibold">{t('errors.ctx.title')}</h2>
	{#if rows.length}
		<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
			{#each rows as [k, v] (k)}
				<dt class="text-text-tertiary">{t(`errors.ctx.${k}`)}</dt>
				<dd class="min-w-0 font-mono text-xs leading-5 wrap-anywhere">{v}</dd>
			{/each}
		</dl>
	{/if}
	{#if headers.length}
		<details>
			<summary class="cursor-pointer text-sm text-text-secondary hover:text-text-primary">
				{t('errors.ctx.headers', { n: headers.length })}
			</summary>
			<dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 font-mono text-xs">
				{#each headers as [k, v] (k)}
					<dt class="text-text-tertiary">{k}</dt>
					<dd class="min-w-0 wrap-anywhere">{v}</dd>
				{/each}
			</dl>
		</details>
	{/if}
	{#if detail.tags?.length}
		<div>
			<h3 class="mb-2 text-xs font-medium text-text-secondary">{t('errors.ctx.tags')}</h3>
			<ul class="flex flex-wrap gap-1.5">
				{#each detail.tags as [k, v], i (i)}
					<li
						class="flex h-6 items-center overflow-hidden rounded-sm border border-border-default font-mono text-xs"
					>
						<span class="border-r border-border-default px-1.5 text-text-tertiary">{k}</span>
						<span class="max-w-60 truncate px-1.5">{v}</span>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
	{#if !rows.length && !headers.length && !detail.tags?.length}
		<p class="text-sm text-text-secondary">{t('errors.ctx.none')}</p>
	{/if}
</section>
