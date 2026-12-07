<script lang="ts">
	// Relative time that ticks; the exact time is in the tooltip and the <time> element.
	import { formatDateTime, timeAgo } from '#lib/utils/time.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	type Props = { ms: number; class?: string };
	let { ms, class: cls }: Props = $props();

	let now = $state(Date.now());
	$effect(() => {
		const id = setInterval(() => (now = Date.now()), 15_000);
		return () => clearInterval(id);
	});
	const exact = $derived(formatDateTime(ms, auth.me?.user.tz));
</script>

<time datetime={new Date(ms).toISOString()} title={exact} class={cls}>{timeAgo(ms, now)}</time>
