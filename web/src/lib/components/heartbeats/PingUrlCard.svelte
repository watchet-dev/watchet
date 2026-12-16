<script lang="ts">
	// The ping URL of a heartbeat (S10-HB-3, S10-HB-4): the success URL, its start and fail variants
	// and a crontab line, each with a copy button, and Regenerate behind the password. Only members
	// who hold heartbeats.manage get the URL, so only they see this card.
	import RotateCw from '@lucide/svelte/icons/rotate-cw';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import ConfirmPassword from '#lib/components/common/ConfirmPassword.svelte';
	import { label } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { curlCommand } from './format.js';

	type Props = {
		id: string;
		name: string;
		url: string;
		onregenerate: (token: string) => Promise<void>;
	};
	let { id, name, url, onregenerate }: Props = $props();
	let open = $state(false);
</script>

<Card.Root>
	<Card.Header class="flex items-center gap-3">
		<Card.Title>{t('heartbeats.url.title')}</Card.Title>
		<Button variant="outline" size="sm" class="ml-auto" onclick={() => (open = true)}>
			<RotateCw />{t('heartbeats.url.regenerate')}
		</Button>
	</Card.Header>
	<Card.Content class="flex flex-col gap-4">
		<p class="text-[0.8125rem] text-text-secondary">{t('heartbeats.url.help')}</p>
		<CodeBlock code={url} />
		<div class="grid grid-cols-2 gap-4">
			<div>
				<span class={label}>{t('heartbeats.url.start')}</span>
				<CodeBlock code={`${url}/start`} />
			</div>
			<div>
				<span class={label}>{t('heartbeats.url.fail')}</span>
				<CodeBlock code={`${url}/fail`} />
			</div>
		</div>
		<div>
			<span class={label}>{t('heartbeats.url.crontab')}</span>
			<CodeBlock code={curlCommand(url)} />
		</div>
		<p class="text-xs text-text-tertiary">{t('heartbeats.url.rid')}</p>
	</Card.Content>
</Card.Root>

<ConfirmPassword
	bind:open
	title={t('heartbeats.url.regenerate_title', { name })}
	action="heartbeat.regenerate"
	target={id}
	confirmLabel={t('heartbeats.url.regenerate')}
	danger
	onconfirm={onregenerate}
>
	{t('heartbeats.url.regenerate_text')}
</ConfirmPassword>
