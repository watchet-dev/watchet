// Permission keys for the members and invites dialogs (S6-PERM-1).
import { PERMISSIONS, type Permission } from '#lib/api/types/core.js';

export const PERMISSION_GROUPS: { id: string; keys: Permission[] }[] = [
	{ id: 'members', keys: ['members.remove', 'members.manage', 'invites.manage'] },
	{ id: 'servers', keys: ['servers.manage', 'servers.commands'] },
	{ id: 'sites', keys: ['sites.manage'] },
	{ id: 'errors', keys: ['errors.projects', 'errors.triage'] },
	{ id: 'alerts', keys: ['alerts.manage'] },
	{ id: 'backups', keys: ['backups.manage', 'backups.restore'] }
];

/** Adds or removes one key and keeps the registry order. */
export function toggle(keys: Permission[], key: Permission, on: boolean): Permission[] {
	return PERMISSIONS.filter((k) => (k === key ? on : keys.includes(k)));
}

/** The keys a new invite starts with: every key the inviter holds except backup restore (D-4). */
export function inviteDefaults(mine: Permission[]): Permission[] {
	return mine.filter((k) => k !== 'backups.restore');
}
