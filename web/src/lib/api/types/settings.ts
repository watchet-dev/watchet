// Workspace settings area (members, invites, audit): docs/spec/impl/stage-0/03-api.md, routes 22-35.
// Member, Invite and AuditEntry are shared Stage 0 types in core.ts.
import type { Invite } from './core.js';

export type { AuditEntry, Invite, Member, Role } from './core.js';

/** 201 answer of POST /w/{ws}/invites and POST /invites (S0-INV-1); `link` is shown once. */
export type InviteCreated = { invite: Invite; link: string; expires_ms: number };
