// Workspace settings area (members, invites, audit): docs/spec/impl/stage-0/03-api.md, routes 22-35.
// Member, Invite and AuditEntry are shared Stage 0 types in core.ts.
import type { Invite, Permission } from './core.js';

export type { AuditEntry, Invite, Member, Permission, Role } from './core.js';

/** Which invite the dialog creates (S6-INV-1): a workspace invite, or a hub admin's new-workspace or ownership one. */
export type InviteMode =
	| { kind: 'workspace'; slug: string; id: string; mine: Permission[] }
	| { kind: 'new_workspace' }
	| { kind: 'ownership'; id: string; name: string };

/** 201 answer of every invite create route (S0-INV-1); `link` is shown once. */
export type InviteCreated = { invite: Invite; link: string; expires_ms: number };
