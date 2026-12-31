import { describe, expect, it } from 'vitest';
import type { Me } from '#lib/api/types/core.js';
import { auth } from '#lib/stores/auth.svelte.js';
import { actionLabel, auditPath, metaLine, telegramName } from './audit.js';

describe('auditPath', () => {
	it.each([
		['acme', { action: 'member.', workspace: 'other' }, '/w/acme/audit?action=member.'],
		['acme', { action: '', workspace: '' }, '/w/acme/audit'],
		[undefined, { action: '', workspace: 'acme' }, '/audit?workspace=acme'],
		[undefined, { action: 'user.', workspace: '' }, '/audit?action=user.']
	])('asks for the log of %s with %j', (slug, filters, path) => {
		expect(auditPath(slug, filters)).toBe(path);
	});
});

describe('actionLabel', () => {
	it('S0-AUD-4 puts an action into words and keeps a code it does not know', () => {
		expect(actionLabel('channel.create')).toBe('Channel created');
		expect(actionLabel('status.message.create')).toBe('Message added to a status page');
		expect(actionLabel('later.added')).toBe('later.added');
	});
});

describe('metaLine', () => {
	it.each([
		[{}, ''],
		[{ name: '', kinds: [] }, ''],
		[{ name: 'Ops', type: 'telegram' }, 'name: Ops · type: Telegram'],
		[{ kind: 'workspace', role: 'developer' }, 'kind: to the workspace · role: Developer'],
		[{ name: 'shop', type: 'http' }, 'name: shop · type: http'],
		[{ from: 'Old', to: 'New' }, 'Old → New'],
		[
			{ from: 'developer', to: 'observer', from_permissions: ['sites.manage'], to_permissions: [] },
			'Developer → Observer · permissions before: Manage sites and SSL checks'
		],
		[{ name: 'New', from: 'Old' }, 'name: New · from: Old'],
		[
			{ fields: ['name', 'alert_after_s'], enabled: { from: true, to: false } },
			'fields: name, alert after s · enabled: yes → no'
		],
		[{ server: { from: 'mail.test:25', to: '' } }, 'server: mail.test:25 → —'],
		[
			{ role: 'developer', permissions: ['sites.manage'] },
			'role: Developer · permissions: Manage sites and SSL checks'
		],
		[{ limits: { sites: 5, servers: null } }, 'limits: Sites: 5'],
		[{ limits: { backup_gb: 20 } }, 'limits: Backup storage: 20'],
		[{ timeout_ms: 5000 }, 'timeout: 5000'],
		[{ fields: ['from', 'security'] }, 'fields: sender, encryption'],
		[
			{ from_status: 'active', purge_at: Date.UTC(2026, 11, 6, 14, 8) },
			'status before: Active · data erased after: Dec 6, 2026, 2:08 PM'
		],
		[{ muted_until_ms: Date.UTC(2026, 11, 6, 14, 8) }, 'muted until: Dec 6, 2026, 2:08 PM']
	])('S0-AUD-4 reads %j', (meta, text) => {
		auth.me = { user: { tz: 'UTC' } } as Me;
		expect(metaLine(meta)).toBe(text);
	});
});

describe('telegramName', () => {
	it.each([
		[{ by: 'Ivan Petrov (@ivan)', telegram_user_id: 42 }, 'Ivan Petrov (@ivan)'],
		[{ by: '' }, ''],
		[{ by: 42 }, ''],
		[{ fields: ['muted_until_ms'] }, '']
	])('S16-TG-7 names the presser of %j', (meta, want) => {
		expect(telegramName(meta)).toBe(want);
	});
});
