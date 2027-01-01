<script lang="ts">
	// The release filter (S24-UI-1): the hub searches the recorded releases and answers the newest first.
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import { api, type Page } from '#lib/api/http.js';
	import type { Release } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { errorMessage } from '#lib/utils/errors.js';

	type Props = { value?: string; base: string; projectId?: string };
	let { value = $bindable(), base, projectId }: Props = $props();

	/** The hub answers with at most this many (S24-REL-4). */
	const LIMIT = 50;
	let open = $state(false);
	let query = $state('');
	/** The option the keyboard is on. */
	let active = $state('');
	let releases = $state.raw<Release[] | null>(null);
	/** What `releases` answers: after more typing they are of the text before. */
	let answered = '';
	let error = $state.raw<unknown>(null);

	$effect(() => {
		if (!open) return;
		const q = query.trim();
		const project = projectId;
		const ctrl = new AbortController();
		const timer = setTimeout(() => void load(q, project, ctrl.signal), q ? 250 : 0);
		return () => {
			clearTimeout(timer);
			ctrl.abort();
		};
	});

	async function load(q: string, project: string | undefined, signal: AbortSignal) {
		try {
			const found = await api.get<Pick<Page<Release>, 'items'>>(`${base}/releases`, {
				query: { project, q: q || undefined },
				signal
			});
			releases = found.items;
			answered = q;
			// The list came after the typing: the keyboard starts on its first release, so Enter picks it at once.
			if (!releases.some((r) => r.release === active)) active = releases[0]?.release ?? '';
			error = null;
		} catch (e) {
			if (!signal.aborted) error = e;
		}
	}

	function handleOpen(next: boolean) {
		if (next) {
			query = '';
			active = value ?? '';
			releases = null;
			answered = '';
			error = null;
		}
		open = next;
	}
	/** Enter right after the typing would pick the first release of the old list. */
	function handleKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && query.trim() !== answered) {
			e.preventDefault();
			e.stopPropagation();
		}
	}
	function handlePick(release?: string) {
		value = release;
		open = false;
	}
</script>

{#snippet note(text: string)}
	<p class="px-2 py-1.5 text-[0.8125rem] text-text-tertiary">{text}</p>
{/snippet}

<Popover.Root bind:open={() => open, handleOpen}>
	<Popover.Trigger
		class={[buttonVariants({ variant: 'outline', size: 'default' }), value && 'text-text-primary']}
		title={value}
	>
		<span class="max-w-40 truncate">{value ?? t('errors.filter.all_releases')}</span>
		<ChevronDown class="size-3.5 text-text-tertiary" />
	</Popover.Trigger>
	<Popover.Content align="start" class="w-80 gap-0 overflow-hidden p-0">
		<Command.Root
			bind:value={active}
			shouldFilter={false}
			label={t('errors.filter.search_releases')}
		>
			<Command.Input
				bind:value={query}
				maxlength={200}
				placeholder={t('errors.filter.search_releases')}
				onkeydown={handleKey}
			/>
			<Command.List>
				{#if value && !query.trim()}
					<Command.Item value="*" onSelect={() => handlePick()}>
						{t('errors.filter.all_releases')}
					</Command.Item>
				{/if}
				{#if error}
					<p class="px-2 py-1.5 text-[0.8125rem] text-danger">{errorMessage(error, 'errors')}</p>
				{:else if releases}
					{#each releases as r (r.release)}
						<Command.Item
							value={r.release}
							checked={r.release === value}
							title={r.release}
							onSelect={() => handlePick(r.release)}
						>
							<span class="flex items-center gap-3">
								<span class="min-w-0 flex-1 truncate font-mono text-xs">{r.release}</span>
								<TimeAgo
									ms={r.first_seen_ms}
									style="short"
									class="shrink-0 text-xs text-text-tertiary"
								/>
							</span>
						</Command.Item>
					{:else}
						{@render note(
							t(query.trim() ? 'errors.filter.no_release_found' : 'errors.filter.no_releases')
						)}
					{/each}
					{#if releases.length === LIMIT}
						{@render note(t('errors.filter.more_releases', { n: LIMIT }))}
					{/if}
				{/if}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
