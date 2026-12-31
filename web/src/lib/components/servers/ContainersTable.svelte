<script lang="ts">
	// Containers from the last sample and the stored list; `onhistory` gives each a button for its history.
	import ChartLine from '@lucide/svelte/icons/chart-line';
	import Pager from '#lib/components/common/Pager.svelte';
	import { formatStamp } from '#lib/utils/time.js';
	import type { Container, DockerState } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { ago, bytes, num } from './format.js';

	type Props = {
		docker: DockerState | null;
		containers: Container[];
		compact?: boolean;
		onhistory?: (container: Container) => void;
	};
	let { docker, containers, compact = false, onhistory }: Props = $props();
</script>

{#if docker?.state === 'unavailable'}
	<Alert.Root class="mb-3">
		<Alert.Description>
			{t('servers.docker.unavailable')}{#if docker.error}: <span class="font-mono text-xs">
					{docker.error}
				</span>{/if}
		</Alert.Description>
	</Alert.Root>
{/if}
{#if docker?.truncated}
	<p class="mb-3 text-xs text-text-tertiary">{t('servers.docker.truncated')}</p>
{/if}
{#if containers.length === 0}
	<p class="py-6 text-center text-[0.8125rem] text-text-tertiary">{t('servers.containers.none')}</p>
{:else}
	<Pager items={containers}>
		{#snippet children(pageItems: typeof containers)}
			<ul class="divide-y divide-border-subtle">
				{#each pageItems as c (c.name)}
					{@const running = c.state === 'running'}
					<!-- On a phone the figures go under the name, which would have no room next to them. -->
					<li class="flex items-center gap-x-3 gap-y-1 py-2.5 max-sm:flex-wrap">
						<StatusDot tone={running ? 'ok' : c.down_since_ms ? 'warning' : 'neutral'} />
						<div class="min-w-0 flex-1">
							<div class="flex items-baseline gap-2">
								<span
									class="max-w-full shrink-0 truncate text-[0.8125rem] font-semibold"
									title={c.name}
								>
									{c.name}
								</span>
								<span class="min-w-0 truncate font-mono text-xs text-text-tertiary" title={c.image}>
									{c.image}
								</span>
							</div>
							{#if !running}
								<div class="text-xs {c.down_since_ms ? 'text-warning' : 'text-text-tertiary'}">
									{c.state}{#if c.down_since_ms}<span
											class="ml-1"
											title={formatStamp(c.down_since_ms)}
										>
											· {t('servers.containers.down_since', { time: ago(c.down_since_ms) })}
										</span>{/if}
								</div>
							{/if}
						</div>
						<div
							class="flex shrink-0 items-baseline gap-4 text-xs leading-5 whitespace-nowrap max-sm:order-last max-sm:w-full max-sm:pl-5"
						>
							<div title={t('servers.containers.cpu_hint')}>
								<span class="text-text-muted">{t('servers.containers.cpu')}</span>
								<span class="inline-block min-w-11 text-right font-mono tabular-nums">
									{c.cpu == null ? '—' : `${num(c.cpu, 1)}%`}
								</span>
							</div>
							<div title={t('servers.containers.ram_hint')}>
								<span class="text-text-muted">{t('servers.containers.ram')}</span>
								<span
									class="inline-block text-right font-mono tabular-nums {compact
										? 'min-w-16'
										: 'min-w-36'}"
								>
									{bytes(c.mem_used)}{#if !compact && c.mem_limit}<span
											class="ml-1 text-text-tertiary"
										>
											/ {bytes(c.mem_limit)}
										</span>{/if}
								</span>
							</div>
						</div>
						{#if onhistory}
							<Button
								variant="ghost"
								size="xs"
								aria-label={t('servers.containers.history_of', { name: c.name })}
								onclick={() => onhistory(c)}
							>
								<ChartLine />{t('servers.containers.history')}
							</Button>
						{/if}
					</li>
				{/each}
			</ul>
		{/snippet}
	</Pager>
{/if}
