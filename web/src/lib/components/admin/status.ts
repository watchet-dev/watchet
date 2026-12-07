// Workspace status transitions (S0-WS-4): which ones a status allows and their confirm action.
import type { Workspace, WorkspaceStatus } from '#lib/api/types/admin.js';

export type Transition = 'suspend' | 'resume' | 'delete' | 'restore';

export function transitions(status: WorkspaceStatus): Transition[] {
	if (status === 'active') return ['suspend', 'delete'];
	if (status === 'suspended') return ['resume', 'delete'];
	return ['restore'];
}

/** Restore is possible only while now < purge_at. */
export function canRestore(w: Workspace, now = Date.now()): boolean {
	return w.status === 'deleted' && w.purge_at != null && now < w.purge_at;
}

export const statusTone = {
	active: 'success',
	suspended: 'warning',
	deleted: 'danger'
} as const;

export type UserChange = 'disable' | 'enable' | 'grant' | 'revoke';
