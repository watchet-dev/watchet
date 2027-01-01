// Account and sign-in request/response types: docs/spec/impl/stage-0/03-api.md, routes 4–12, and
// two-factor sign-in (docs/spec/impl/stage-18/00-totp.md); API tokens: docs/spec/impl/stage-26/00-public-api.md.
import type { Lang, NavLayout, Permission, Session } from './core.js';

/** POST /auth/login → 200 Me, or a LoginChallenge for an account with TOTP on. */
export type LoginBody = { email: string; password: string };

/** The code step of a sign-in with TOTP: POST /auth/login/totp `{ticket, code}` → 200 Me (S18-LOG-1). */
export type LoginChallenge = { totp_required: true; ticket: string; expires_ms: number };

/** PATCH /account → 200 SelfUser; at least one field. */
export type AccountPatch = { name?: string; tz?: string; lang?: Lang; nav?: NavLayout };

/** POST /account/password → 204; revokes every other session. `code` when TOTP is on (S18-CNF-2). */
export type PasswordChange = { current: string; new: string; code?: string };

/** GET /auth/sessions (not paged). */
export type SessionList = { items: Session[] };

/** GET /account/totp (S18-ENR-5). */
export type TotpStatus = { enabled: boolean; since_ms: number | null; recovery_codes_left: number };

/** POST /account/totp/setup `{password}` (S18-ENR-1); `qr` is a PNG data URL. */
export type TotpSetup = { secret: string; uri: string; qr: string; expires_ms: number };

/** POST /account/totp/enable `{code}` and /account/totp/recovery-codes `{password, code}`. */
export type RecoveryCodes = { recovery_codes: string[] };

/** An API token as its owner and the workspace owner see it; the secret is only in ApiTokenCreated (S26-TOK-1). */
export type ApiToken = {
	id: string;
	name: string;
	user: { id: string; name: string; email: string };
	workspace: { id: string; slug: string; name: string };
	permissions: Permission[];
	can_delete: boolean;
	created_ms: number;
	expires_ms: number | null;
	last_used_ms: number | null;
};

/** GET /account/tokens and /w/{ws}/tokens (not paged). */
export type ApiTokenList = { items: ApiToken[] };

/** POST /account/tokens with a confirm token `token.create` → 201 ApiTokenCreated. */
export type ApiTokenBody = {
	workspace_id: string;
	name: string;
	permissions: Permission[];
	can_delete: boolean;
	expires_days: number | null;
};
export type ApiTokenCreated = { secret: string; token: ApiToken };
