<script lang="ts">
	// Says that API tokens outlive a new password and "Sign out everywhere" (S26-TOK-6).
	import { t, tn } from '#lib/i18n/index.svelte.js';

	/** `count` is null when the tokens could not be read. */
	type Props = { count: number | null; after: 'password' | 'sessions' };
	let { count, after }: Props = $props();
</script>

{#if count !== 0}
	<p class="text-xs text-text-tertiary">
		{count === null
			? t(`account.tokens.kept_unread.${after}`)
			: tn(`account.tokens.kept.${after}`, count, { n: count })}
	</p>
{/if}
