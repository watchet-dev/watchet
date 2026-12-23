<script lang="ts">
	// Fields of a DNS check in the add/edit site sheet: the name, the record type, who is asked, and
	// the expected records, which "Fill with current records" takes from the present answer (S22-UI-1).
	import Download from '@lucide/svelte/icons/download';
	import { api, ws } from '#lib/api/http.js';
	import type { DnsRecords } from '#lib/api/types/sites.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { DNS_MODES, DNS_TYPES, dnsQuestion, type SiteForm } from './form.js';

	type Props = {
		form: SiteForm;
		errors: Record<string, string>;
		slug: string;
		onfail: (e: unknown) => void;
	};
	let { form = $bindable(), errors, slug, onfail }: Props = $props();
	let filling = $state(false);
	let note = $state('');

	function outcome(found: DnsRecords): string {
		if (found.error) return t('sites.dns.fill_failed', { error: found.error });
		if (found.omitted) return t('sites.dns.fill_omitted', { n: found.omitted });
		return found.records.length ? '' : t('sites.dns.fill_none');
	}

	async function handleFill() {
		const target = form;
		const asked = dnsQuestion(form);
		// The form may have moved on to another question or another check by the time of the answer.
		const stale = () =>
			form !== target || JSON.stringify(dnsQuestion(form)) !== JSON.stringify(asked);
		filling = true;
		note = '';
		try {
			const found = await api.post<DnsRecords>(ws(slug, '/sites/dns-records'), asked);
			if (stale()) return;
			if (found.records.length) form.dns_records = found.records.join('\n');
			note = outcome(found);
		} catch (e) {
			if (!stale()) onfail(e);
		} finally {
			filling = false;
		}
	}
</script>

<div class="grid grid-cols-[1fr_8rem] gap-3">
	<Field label={t('sites.dns.host')} id="site-host" error={errors.host}>
		<Input
			id="site-host"
			class="font-mono"
			aria-invalid={!!errors.host}
			placeholder="example.com"
			autocomplete="off"
			spellcheck={false}
			bind:value={form.host}
		/>
	</Field>
	<Field label={t('sites.dns.type')} id="site-dns-type" error={errors.dns_type}>
		<Select.Root
			type="single"
			bind:value={
				() => form.dns_type,
				(v) => {
					const kind = DNS_TYPES.find((x) => x === v);
					if (kind) form.dns_type = kind;
				}
			}
		>
			<Select.Trigger id="site-dns-type" class="w-full" aria-invalid={!!errors.dns_type}>
				{form.dns_type}
			</Select.Trigger>
			<Select.Content>
				{#each DNS_TYPES as kind (kind)}<Select.Item value={kind} label={kind} />{/each}
			</Select.Content>
		</Select.Root>
	</Field>
</div>

<Field
	label={t('sites.dns.server')}
	id="site-dns-server"
	optional
	help={t('sites.dns.server_hint')}
	error={errors.dns_server}
>
	<Input
		id="site-dns-server"
		class="font-mono"
		aria-invalid={!!errors.dns_server}
		placeholder="ns1.example.com"
		autocomplete="off"
		spellcheck={false}
		bind:value={form.dns_server}
	/>
</Field>

<Field
	label={t('sites.dns.mode')}
	id="site-dns-mode"
	help={t(`sites.dns.mode_hint.${form.dns_mode}`)}
	error={errors.dns_mode}
>
	<ToggleGroup.Root
		id="site-dns-mode"
		type="single"
		variant="outline"
		size="sm"
		aria-label={t('sites.dns.mode')}
		bind:value={
			() => form.dns_mode,
			(v) => {
				const mode = DNS_MODES.find((x) => x === v);
				if (mode) form.dns_mode = mode;
			}
		}
	>
		{#each DNS_MODES as mode (mode)}
			<ToggleGroup.Item value={mode}>{t(`sites.dns.mode.${mode}`)}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
</Field>

{#if form.dns_mode !== 'absent'}
	<Field
		label={t('sites.dns.records')}
		id="site-dns-records"
		help={t(`sites.dns.records_hint.${form.dns_type}`)}
		error={errors.dns_records}
	>
		<Textarea
			id="site-dns-records"
			class="min-h-20 font-mono"
			aria-invalid={!!errors.dns_records}
			rows={3}
			spellcheck={false}
			bind:value={form.dns_records}
		/>
	</Field>
	<div class="flex items-center gap-3">
		<Button
			variant="outline"
			size="sm"
			disabled={filling || !form.host.trim()}
			onclick={handleFill}
		>
			<Download />{filling ? t('sites.dns.filling') : t('sites.dns.fill')}
		</Button>
		<p class="min-w-0 text-xs break-words text-text-tertiary" role="status">{note}</p>
	</div>
{/if}
