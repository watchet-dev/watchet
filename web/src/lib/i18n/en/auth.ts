// Sign-in screen.
export default {
	'auth.login.title': 'Sign in',
	'auth.login.email': 'Email',
	'auth.login.password': 'Password',
	'auth.login.submit': 'Sign in',
	'auth.login.submitting': 'Signing in…',
	'auth.login.invalid': 'Wrong email or password.',
	'auth.login.no_account': 'No account? Ask your hub admin or a workspace developer for an invite.',
	// Accepting an invite (/invite#<token>).
	'auth.invite.title': 'Accept the invite',
	'auth.invite.to_workspace': '{inviter} invites you to {name} as {role}.',
	'auth.invite.to_new':
		'{inviter} invites you to create your own workspace on this hub. You will be its owner.',
	'auth.invite.to_owner':
		'Hub admin {inviter} invites you to become the owner of {name}. The current owner, if any, stays as a developer.',
	'auth.invite.ws_name': 'Workspace name',
	'auth.invite.ws_slug': 'Address',
	'auth.invite.ws_slug_help':
		'Part of the workspace URL: a-z, 0-9 and dashes. It cannot be changed later.',
	'auth.invite.for': 'For {email}. Valid until {date}.',
	'auth.invite.invalid':
		'This invite link is invalid or has expired. Ask the person who sent it for a new one.',
	'auth.invite.missing':
		'No invite in this tab. Open the link from your invite again; it works until it expires.',
	'auth.invite.home': 'Go to Watchet',
	'auth.invite.name': 'Your name',
	'auth.invite.repeat': 'Repeat password',
	'auth.invite.create': 'Create account and join',
	'auth.invite.have_account': 'Already have an account?',
	'auth.invite.exists': 'You already have an account. Sign in to accept.',
	'auth.invite.mismatch': 'This invite is for {email}, and you are signed in as {me}.',
	'auth.invite.sign_out': 'Sign out',
	'auth.invite.join': 'Join',
	'auth.error.invite_email_mismatch': 'This invite is for another email.',
	'auth.field.taken': 'This address is taken. Choose another one.',
	// The code step of a sign-in with two-factor sign-in on.
	'auth.login.code_title': 'Two-factor sign-in',
	'auth.login.code_text':
		'Enter the code from your authenticator app. No access to your phone? Enter one of your recovery codes.',
	'auth.login.verify': 'Verify',
	'auth.login.verifying': 'Verifying…',
	'auth.login.back': 'Back',
	'auth.login.code_invalid':
		'Wrong code. Enter the current code from the app or an unused recovery code.',
	'auth.login.code_wait': 'Too many attempts, retry in {s} s or enter a recovery code.',
	'auth.login.code_expired': 'The sign-in expired. Enter your password again.'
};
