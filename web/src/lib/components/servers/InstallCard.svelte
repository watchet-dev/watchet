<script lang="ts">
	// Never-connected server (stage-1 B.2 "Lost enroll response"): the code is shown only once, so
	// the card offers "New install command", which is rotate-token.
	import KeyRound from '@lucide/svelte/icons/key-round';
	import type { Server } from '#lib/api/types/servers.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { clock } from './format.js';

	type Props = { server: Server; canWrite: boolean; onrotate: () => void };
	let { server, canWrite, onrotate }: Props = $props();
	const pending = $derived(
		server.enroll_pending &&
			server.enroll_expires_ms != null &&
			server.enroll_expires_ms > Date.now()
	);
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>{t('servers.install.title')}</Card.Title>
		<Card.Description>
			{pending && server.enroll_expires_ms
				? t('servers.install.pending', { time: clock(server.enroll_expires_ms) })
				: t('servers.install.expired')}
		</Card.Description>
		{#if canWrite}
			<Card.Action>
				<Button variant="outline" onclick={onrotate}>
					<KeyRound />{t('servers.install.new')}
				</Button>
			</Card.Action>
		{/if}
	</Card.Header>
</Card.Root>
