// Account and sign-in request/response types: docs/spec/impl/stage-0/03-api.md, routes 4–12.
import type { Lang, Session } from './core.js';

/** POST /auth/login → 200 Me. */
export type LoginBody = { email: string; password: string };

/** PATCH /account → 200 SelfUser; at least one field. */
export type AccountPatch = { name?: string; tz?: string; lang?: Lang };

/** POST /account/password → 204; revokes every other session. */
export type PasswordChange = { current: string; new: string };

/** GET /auth/sessions (not paged). */
export type SessionList = { items: Session[] };
