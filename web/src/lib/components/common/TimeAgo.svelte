<script lang="ts">
	// Relative time that ticks; the exact time is in the tooltip and the <time> element. Tables use
	// `style="short"` ("3 min. ago").
	import { formatDateTime, timeAgo } from '#lib/utils/time.js';

	type Props = { ms: number; style?: Intl.RelativeTimeFormatStyle; class?: string };
	let { ms, style = 'long', class: cls }: Props = $props();

	let now = $state(Date.now());
	$effect(() => {
		const id = setInterval(() => (now = Date.now()), 15_000);
		return () => clearInterval(id);
	});
</script>

<time datetime={new Date(ms).toISOString()} title={formatDateTime(ms)} class={cls}>
	{timeAgo(ms, now, style)}
</time>
