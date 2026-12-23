// Permission keys for the members and invites dialogs (S6-PERM-1).
import { PERMISSIONS, type Permission, type Role } from '#lib/api/types/core.js';

export const PERMISSION_GROUPS: { id: string; keys: Permission[] }[] = [
	{ id: 'members', keys: ['members.remove', 'members.manage', 'invites.manage'] },
	{ id: 'servers', keys: ['servers.manage', 'servers.commands'] },
	{ id: 'sites', keys: ['sites.manage'] },
	{ id: 'heartbeats', keys: ['heartbeats.manage'] },
	{ id: 'groups', keys: ['groups.manage'] },
	{ id: 'maintenance', keys: ['maintenance.manage'] },
	{ id: 'status', keys: ['status.manage'] },
	{ id: 'errors', keys: ['errors.projects', 'errors.triage'] },
	{ id: 'alerts', keys: ['alerts.manage'] },
	{ id: 'backups', keys: ['backups.manage', 'backups.restore'] }
];

/** Adds or removes one key and keeps the registry order. */
export function toggle(keys: Permission[], key: Permission, on: boolean): Permission[] {
	return PERMISSIONS.filter((k) => (k === key ? on : keys.includes(k)));
}

/** How many keys a member or invite grants; only a developer's keys vary, so other roles give null. */
export const grantedKeys = (role: Role, keys: Permission[]): number | null =>
	role === 'developer' ? keys.length : null;

/** The keys a new invite starts with: every key the inviter holds except backup restore (D-4). */
export function inviteDefaults(mine: Permission[]): Permission[] {
	return mine.filter((k) => k !== 'backups.restore');
}
