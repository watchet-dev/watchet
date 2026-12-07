<script lang="ts">
	// A short result line under the page header (Run now started, a refused action); fades after 6 s.
	type Props = { notice: { text: string; ok: boolean; at: number } | null };
	let { notice }: Props = $props();

	let shown = $state(false);
	$effect(() => {
		if (!notice) return;
		shown = true;
		const timer = setTimeout(() => (shown = false), 6000);
		return () => clearTimeout(timer);
	});
</script>

{#if notice && shown}
	<div
		role="status"
		class="mb-4 rounded-lg border px-4 py-2.5 text-[13px] text-text-primary {notice.ok
			? 'border-success-edge bg-success-tint'
			: 'border-danger-edge bg-danger-tint'}"
	>
		{notice.text}
	</div>
{/if}
