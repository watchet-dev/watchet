<script lang="ts">
	// The recovery codes, shown once after turning TOTP on or making new ones (S18-ENR-2,
	// S18-ENR-4), with Copy and Download.
	import Download from '@lucide/svelte/icons/download';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import { recoveryFile } from '#lib/components/common/twofactor.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { codes: string[] };
	let { codes }: Props = $props();

	const file = $derived(
		recoveryFile(
			t('account.totp.file_title'),
			codes,
			auth.me?.public_url || location.origin,
			auth.me?.user.email ?? ''
		)
	);

	function handleDownload() {
		const url = URL.createObjectURL(new Blob([file], { type: 'text/plain' }));
		const a = document.createElement('a');
		a.href = url;
		a.download = 'watchet-recovery-codes.txt';
		a.click();
		setTimeout(() => URL.revokeObjectURL(url), 1000);
	}
</script>

<Callout tone="warning">{t('account.totp.codes_once')}</Callout>
<ul
	class="mt-4 grid grid-cols-2 gap-x-6 gap-y-1.5 rounded-lg border border-border-subtle bg-canvas p-4 font-mono text-sm"
	aria-label={t('account.totp.codes_label')}
>
	{#each codes as code (code)}<li>{code}</li>{/each}
</ul>
<div class="mt-3 flex gap-2">
	<CopyButton text={codes.join('\n')} label={t('common.copy')} />
	<Button variant="outline" size="sm" onclick={handleDownload}>
		<Download aria-hidden="true" />{t('account.totp.download')}
	</Button>
</div>
