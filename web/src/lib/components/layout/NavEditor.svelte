<script lang="ts">
	// The customizing mode of the sidebar (S0-NAV-5). While a row is dragged the list itself stays as it was: the row
	// follows the pointer and the others move aside by transforms, so the pointer never loses its element. The new
	// order is taken on the drop.
	import { onMount, tick } from 'svelte';
	import { flip } from 'svelte/animate';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { nav } from '#lib/nav.js';
	import { navMenu } from '#lib/stores/nav-menu.svelte.js';
	import type { ShownItem } from './nav-items.js';
	import {
		arrange,
		canHide,
		dropAt,
		HIDDEN_LINE,
		isHidden,
		isSecondary,
		isStandard,
		moved,
		STANDARD
	} from './nav-layout.js';
	import type { NavLayout } from '#lib/api/types/core.js';
	import NavEditorRow from './NavEditorRow.svelte';

	type Props = { items: ShownItem[]; onclose: () => void };
	let { items, onclose }: Props = $props();

	/** The gap before the group at the end. */
	const GAP = '#gap';
	/** `grab` is where in the row the pointer holds it; `top` its place in the list; `lines` the list at the start. */
	type Drag = {
		id: string;
		grab: number;
		top: number;
		lines: { key: string; height: number }[];
	};
	let drag = $state.raw<Drag | null>(null);
	let list = $state<HTMLUListElement | null>(null);
	let done = $state<HTMLElement | null>(null);
	let said = $state('');

	const byId = $derived(new Map(items.map((it) => [it.id, it])));
	const lines = $derived(linesOf(navMenu.layout));
	const place = $derived.by(() => {
		if (!drag) return null;
		const { shown, hidden } = peersOf(drag.id);
		const at = dropAt(drag.lines, drag.id, drag.top, {
			shown,
			hidden: canHide(drag.id) ? hidden : null
		});
		return { ...at, peers: at.hidden ? hidden : shown };
	});
	const preview = $derived(
		drag && place ? moved(nav, navMenu.layout, drag.id, place) : navMenu.layout
	);
	/** Tops of the lines now and after a drop. */
	const now = $derived(topsOf(lines));
	const next = $derived(topsOf(linesOf(preview)));

	function linesOf(layout: NavLayout): string[] {
		const rows = arrange(items, layout);
		const shown = rows.filter((it) => !isHidden(layout, it.id));
		const ids = (part: ShownItem[]) => part.map((it) => it.id);
		return [
			...ids(shown.filter((it) => !isSecondary(it))),
			GAP,
			...ids(shown.filter(isSecondary)),
			HIDDEN_LINE,
			...ids(rows.filter((it) => isHidden(layout, it.id)))
		];
	}

	function topsOf(keys: string[]) {
		const heights = new Map(drag?.lines.map((l) => [l.key, l.height]));
		let y = 0;
		return new Map(
			keys.map((key) => {
				const top = y;
				y += heights.get(key) ?? 0;
				return [key, top];
			})
		);
	}

	/** The other rows of a section's group, in the menu and among the hidden ones. */
	function peersOf(id: string) {
		const own = byId.get(id);
		const peers = arrange(items, navMenu.layout).filter(
			(it) => own && it.id !== id && isSecondary(it) === isSecondary(own)
		);
		const part = (hidden: boolean) =>
			peers.filter((it) => isHidden(navMenu.layout, it.id) === hidden).map((it) => it.id);
		return { shown: part(false), hidden: part(true) };
	}

	function grab(e: PointerEvent & { currentTarget: HTMLElement }, id: string) {
		const on = e.target as Element;
		if (drag || !list || e.button !== 0 || on.closest('[data-eye]')) return;
		// A finger on the row scrolls the list; it drags by the handle.
		if (e.pointerType !== 'mouse' && !on.closest('[data-handle]')) return;
		const row = e.currentTarget;
		row.setPointerCapture(e.pointerId);
		const top = row.offsetTop;
		const heights = Array.from(list.children, (el) => (el as HTMLElement).offsetHeight);
		drag = {
			id,
			grab: e.clientY - list.getBoundingClientRect().top - top,
			top,
			lines: lines.map((key, i) => ({ key, height: heights[i] }))
		};
	}

	async function follow(e: PointerEvent & { currentTarget: HTMLElement }) {
		if (!drag || !list) return;
		const row = e.currentTarget;
		const box = list.getBoundingClientRect();
		const top = e.clientY - box.top - drag.grab;
		// A section that cannot be hidden stops above the "Hidden" heading.
		const end = canHide(drag.id) ? box.height : (now.get(HIDDEN_LINE) ?? 0);
		drag = { ...drag, top: Math.min(Math.max(top, 0), end - row.offsetHeight) };
		await tick();
		row.scrollIntoView({ block: 'nearest' });
	}

	function drop() {
		if (!drag) return;
		const layout = preview;
		const same = linesOf(layout).join() === lines.join();
		drag = null;
		if (!same) navMenu.save(layout);
	}

	/** One place up or down with the arrow keys; the handle keeps the focus, which a moved element loses. */
	async function step(item: ShownItem, by: 1 | -1, handle: HTMLElement) {
		const hidden = isHidden(navMenu.layout, item.id);
		const peers = peersOf(item.id)[hidden ? 'hidden' : 'shown'];
		const before = lines.slice(0, lines.indexOf(item.id));
		const index = peers.filter((id) => before.includes(id)).length + by;
		if (index < 0 || index > peers.length) return;
		navMenu.save(moved(nav, navMenu.layout, item.id, { hidden, peers, index }));
		said = t('shell.nav.moved', {
			name: t(item.labelKey),
			n: index + 1,
			total: peers.length + 1
		});
		await tick();
		handle.focus();
	}

	async function toggle(item: ShownItem, eye: HTMLElement) {
		const hide = !isHidden(navMenu.layout, item.id);
		navMenu.setHidden(item.id, hide);
		said = t(hide ? 'shell.nav.now_hidden' : 'shell.nav.now_shown', { name: t(item.labelKey) });
		await tick();
		eye.focus();
	}

	function reset() {
		const before = navMenu.layout;
		navMenu.saveWithUndo(STANDARD, t('shell.nav.was_reset'), () => navMenu.save(before));
	}

	/** Esc drops a drag, then closes the mode; in a dialog or the mobile drawer it belongs to those. */
	function key(e: KeyboardEvent) {
		if (e.key !== 'Escape' || e.defaultPrevented) return;
		if (drag) drag = null;
		else if (
			!(e.target as Element).closest?.('[role="dialog"], [role="alertdialog"], [role="menu"]')
		)
			onclose();
	}

	onMount(() => done?.focus({ preventScroll: true }));
</script>

<svelte:window onkeydown={key} />

<ul bind:this={list} class="relative" aria-label={t('shell.nav.editor')}>
	{#each lines as line (line)}
		{@const item = byId.get(line)}
		{@const lifted = drag?.id === line}
		{@const shift = drag ? (lifted ? drag.top : (next.get(line) ?? 0)) - (now.get(line) ?? 0) : 0}
		<li
			animate:flip={{ duration: 200 }}
			style:transform={shift ? `translateY(${shift}px)` : undefined}
			class={[
				item && 'pb-0.5',
				drag && (lifted ? 'relative z-10' : 'transition-transform duration-150')
			]}
			onpointerdown={item ? (e) => grab(e, item.id) : undefined}
			onpointermove={item ? follow : undefined}
			onpointerup={item ? drop : undefined}
			onpointercancel={() => (drag = null)}
		>
			{#if item}
				<NavEditorRow
					{item}
					{lifted}
					hidden={lifted && place ? place.hidden : isHidden(navMenu.layout, item.id)}
					onstep={(by: 1 | -1, handle: HTMLElement) => step(item, by, handle)}
					ontoggle={(eye: HTMLElement) => toggle(item, eye)}
				/>
			{:else if line === GAP}
				<div class="h-4"></div>
			{:else}
				<div class="mt-3 border-t border-line px-2.5 pt-3 pb-2 text-xs text-text-muted">
					<div class="text-[0.6875rem] font-semibold tracking-wider uppercase">
						{t('shell.nav.hidden')}
					</div>
					<p class="mt-1">
						{t(
							line === lines[lines.length - 1] ? 'shell.nav.hidden_empty' : 'shell.nav.hidden_help'
						)}
					</p>
				</div>
			{/if}
		</li>
	{/each}
</ul>
<p class="sr-only" role="status">{said}</p>
<!-- In sight also when the list is longer than the screen. -->
<div class="sticky -bottom-[1.125rem] z-20 mb-2 grid grid-cols-2 gap-2 bg-canvas py-2">
	<Button variant="outline" disabled={isStandard(navMenu.layout)} onclick={reset}>
		{t('shell.nav.reset')}
	</Button>
	<Button bind:ref={done} onclick={onclose}>{t('shell.nav.done')}</Button>
</div>
