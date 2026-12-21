# TOTP two-factor sign-in

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S18-UI-1 | In English and Russian on a hub built from this commit, computing codes from the secret the setup shows: turn two-factor sign-in on (password, QR code and secret, a code, the recovery codes with Copy and Download); sign out and in with a code and with a recovery code; a wrong code and a code already used are refused; changing the password and an admin's dangerous action ask for the code; a workspace owner requires it in Settings → Security, the members list shows the 2FA marks, a member without it sees only the "Turn on two-factor sign-in" screen and the API answers `403 totp_required`; Admin → Users resets a regular user's two-factor sign-in; `watchet user reset-2fa` resets an admin's. | Pass: every step, in English and Russian. The workspace sidebar stays visible on the "Turn on two-factor sign-in" screen, as it does on the "No access" card. Turning it off with a recovery code was checked on 0dcf20c. On d8b99d4, in English: removing a workspace member asks for the password and a code, refuses a wrong code and removes the member with the right one; on a hub opened over plain HTTP, Copy in the recovery codes and invite dialogs copies the codes and the link, where the same build without the fix copied nothing and still showed "Copied". | 2026-12-21 | 3fcf149 |
| S18-A1 | With a real authenticator app on a phone: scan the QR code, sign in with its codes and with a recovery code, turn two-factor sign-in off and on again. | | | |
