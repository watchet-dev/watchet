// Account page: profile, password, sessions, appearance.
export default {
	'account.title': 'Account',
	'account.subtitle': 'Your profile, sign-in sessions and display settings',
	'account.saved': 'Saved',

	'account.profile.title': 'Profile',
	'account.profile.name': 'Name',
	'account.profile.email': 'Email',
	'account.profile.tz': 'Time zone',

	'account.password.title': 'Password',
	'account.password.text': 'Changing it signs you out on every other device.',
	'account.password.current': 'Current password',
	'account.password.new': 'New password',
	'account.password.repeat': 'Repeat new password',
	'account.password.rule': 'At least 10 characters.',
	'account.password.mismatch': 'The passwords do not match.',
	'account.password.wrong': 'The current password is wrong.',
	'account.password.submit': 'Change password',
	'account.password.done': 'Password changed. Other sessions were signed out.',

	'account.sessions.title': 'Sessions',
	'account.sessions.text': 'Browsers signed in to your account.',
	'account.sessions.all': 'Sign out everywhere',
	'account.sessions.current': 'This browser',
	'account.sessions.signed_in': 'signed in {when}',
	'account.sessions.seen': 'last active',
	'account.sessions.revoke': 'Revoke',

	'account.appearance.title': 'Appearance',
	'account.appearance.density': 'Density',
	'account.appearance.comfortable': 'Comfortable',
	'account.appearance.compact': 'Compact',
	'account.appearance.density_help': 'Saved in this browser only.',

	'account.totp.title': 'Two-factor sign-in',
	'account.totp.text':
		'Asks for a code from an authenticator app after your password. Turning it on or off signs you out on every other device.',
	'account.totp.on': 'On',
	'account.totp.off': 'Off',
	'account.totp.off_text': 'Only your password protects the account.',
	'account.totp.since': 'since {date}',
	'account.totp.left.one': '{n} recovery code left',
	'account.totp.left.other': '{n} recovery codes left',
	'account.totp.enable': 'Turn on',
	'account.totp.disable': 'Turn off',
	'account.totp.renew': 'New recovery codes',
	'account.totp.enable_title': 'Turn on two-factor sign-in',
	'account.totp.step_password': 'Enter your password to start.',
	'account.totp.step_scan':
		'Scan the QR code with an authenticator app or enter the secret by hand, then enter the 6-digit code the app shows.',
	'account.totp.step_codes': 'Two-factor sign-in is on. Other devices were signed out.',
	'account.totp.continue': 'Continue',
	'account.totp.qr_alt': 'QR code for your authenticator app',
	'account.totp.secret': 'Secret',
	'account.totp.codes_once':
		'Save these recovery codes somewhere safe: each one signs you in once without your phone. They are shown only now.',
	'account.totp.codes_label': 'Recovery codes',
	'account.totp.download': 'Download',
	'account.totp.file_title': 'Watchet recovery codes',
	'account.totp.disable_title': 'Turn off two-factor sign-in?',
	'account.totp.disable_text':
		'Your authenticator app and recovery codes stop working, and other devices are signed out.',
	'account.totp.renew_title': 'New recovery codes',
	'account.totp.renew_text': 'The old recovery codes stop working.',

	'account.tokens.title': 'API tokens',
	'account.tokens.text':
		'Let your scripts read Watchet and change what you allow. A token works in one workspace and never has more rights than you.',
	'account.tokens.create': 'Create token',
	'account.tokens.empty': 'No tokens yet.',
	'account.tokens.no_workspace':
		'You are not a member of any workspace, so there is nothing a token could open.',
	'account.tokens.kept.password.one':
		'A new password does not revoke your {n} API token. Revoke it below if you no longer trust it.',
	'account.tokens.kept.password.other':
		'A new password does not revoke your {n} API tokens. Revoke below the ones you no longer trust.',
	'account.tokens.kept.sessions.one': 'Signing out everywhere does not revoke your {n} API token.',
	'account.tokens.kept.sessions.other':
		'Signing out everywhere does not revoke your {n} API tokens.',
	'account.tokens.kept_unread.password':
		'A new password does not revoke your API tokens, if you have any.',
	'account.tokens.kept_unread.sessions':
		'Signing out everywhere does not revoke your API tokens, if you have any.',
	'account.tokens.copy': 'Copy token',
	'account.tokens.create_title': 'New API token',
	'account.tokens.create_text': 'You see the token once, right after it is created.',
	'account.tokens.name': 'Name',
	'account.tokens.name_help':
		'What uses it, such as "Deploy script". The audit log shows this name.',
	'account.tokens.workspace': 'Workspace',
	'account.tokens.lifetime': 'Valid for',
	'account.tokens.days': '{n} days',
	'account.tokens.forever': 'No end date',
	'account.tokens.rights': 'What it may change',
	'account.tokens.rights_text':
		'The token reads everything you see in the workspace. It changes only what you tick here; the ping URLs of heartbeats and the addresses of channels show only with their right.',
	'account.tokens.reads_only':
		'The token only reads: you have no rights to change anything in this workspace.',
	'account.tokens.perm.sites.manage': 'Add, edit, pause and check sites and certificates',
	'account.tokens.perm.servers.manage': 'Add and edit servers',
	'account.tokens.perm.heartbeats.manage':
		'Add, edit and pause heartbeats, and see their ping URLs',
	'account.tokens.perm.groups.manage': 'Create and rename groups',
	'account.tokens.perm.maintenance.manage': 'Plan, start and end maintenance windows',
	'account.tokens.perm.status.manage': 'Edit status pages and incident messages',
	'account.tokens.perm.errors.projects': 'Create and edit error projects',
	'account.tokens.perm.errors.triage': 'Resolve, ignore and reopen issues',
	'account.tokens.perm.alerts.manage': 'Edit alert rules and acknowledge incidents',
	'account.tokens.perm.backups.manage': 'Run backup jobs and change their settings',
	'account.tokens.delete': 'May also delete in these areas',
	'account.tokens.delete_hint':
		'Without this, the token cannot delete anything, even in the areas ticked above.',
	'account.tokens.created_title': 'Token created',
	'account.tokens.once': 'Copy the token now. It will not be shown again.',
	'account.tokens.try': 'Try it: this command lists the sites of the workspace.',
	'account.tokens.connect': 'Or connect an AI assistant. For Claude Code:',
	'account.error.token_limit':
		'You already have 5 tokens in this workspace. Revoke one you no longer need and try again.',
	'account.field.not_allowed':
		'Your rights in this workspace have changed. Close the dialog and open it again.'
};
