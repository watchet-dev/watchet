// Account and sign-in request/response types: docs/spec/impl/stage-0/03-api.md, routes 4–12, and
// two-factor sign-in (docs/spec/impl/stage-18/00-totp.md).
import type { Lang, NavLayout, Session } from './core.js';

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
