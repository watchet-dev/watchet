<script lang="ts">
	// Confirm-password dialog for dangerous actions (stage-0 spec, "Common rules"; 04-security.md
	// "Confirm tokens"): exchanges the password for a token, then runs `onconfirm(token)`.
	import { Dialog } from 'bits-ui';
	import type { Snippet } from 'svelte';
	import { confirm } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from './errors.js';
	import { btn, fieldError, input, label as labelCls } from './styles.js';

	type Props = {
		open: boolean;
		title: string;
		action: string;
		target: string;
		confirmLabel: string;
		danger?: boolean;
		onconfirm: (token: string) => Promise<void>;
		children?: Snippet;
	};
	let {
		open = $bindable(),
		title,
		action,
		target,
		confirmLabel,
		danger = false,
		onconfirm,
		children
	}: Props = $props();

	let password = $state('');
	let busy = $state(false);
	let error = $state('');
	const id = $props.id();

	$effect(() => {
		if (!open) {
			password = '';
			error = '';
		}
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await onconfirm(await confirm(password, action, target));
			open = false;
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class="fixed top-1/2 left-1/2 z-50 w-[420px] -translate-x-1/2 -translate-y-1/2 rounded-xl border border-border-default bg-surface-raised p-5 shadow-2xl"
		>
			<form onsubmit={submit}>
				<Dialog.Title class="text-base font-semibold">{title}</Dialog.Title>
				<Dialog.Description class="mt-1 text-[13px] text-text-secondary">
					{#if children}{@render children()}{:else}{t('shell.confirm.text')}{/if}
				</Dialog.Description>
				<label for="{id}-pw" class="{labelCls} mt-4">{t('shell.confirm.password')}</label>
				<input
					id="{id}-pw"
					type="password"
					autocomplete="current-password"
					required
					class={input}
					bind:value={password}
					aria-invalid={error ? 'true' : undefined}
					aria-describedby={error ? `${id}-err` : undefined}
				/>
				{#if error}<p id="{id}-err" class={fieldError}>{error}</p>{/if}
				<div class="mt-5 flex justify-end gap-2">
					<Dialog.Close type="button" class={btn('secondary')}>{t('common.cancel')}</Dialog.Close>
					<button
						type="submit"
						class={btn(danger ? 'danger' : 'primary')}
						disabled={busy || !password}
					>
						{confirmLabel}
					</button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
