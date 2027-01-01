<script lang="ts">
	// Says that API tokens outlive a new password and "Sign out everywhere" (S26-TOK-6).
	import { tn } from '#lib/i18n/index.svelte.js';

	type Props = { count: number; after: 'password' | 'sessions' };
	let { count, after }: Props = $props();
</script>

{#if count > 0}
	<p class="text-xs text-text-tertiary">
		{tn(`account.tokens.kept.${after}`, count, { n: count })}
	</p>
{/if}
