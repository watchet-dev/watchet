// App shell: sidebar, workspace picker, "No access", "Page not found", confirm-password dialog.
export default {
	'shell.skip': 'Skip to content',
	'shell.sidebar': 'Sidebar',
	'shell.nav': 'Main',
	'shell.collapse': 'Collapse sidebar',
	'shell.expand': 'Expand sidebar',
	'shell.menu': 'Open menu',
	'shell.language': 'Language',
	'shell.user_menu': 'Account menu',
	'shell.account': 'Account',
	'shell.sign_out': 'Sign out',
	'shell.about': 'About Watchet',
	'shell.about.copyright': '© 2026 The Watchet authors',
	'shell.about.license':
		'Watchet is free software: you may redistribute and modify it under the GNU Affero General Public License, version 3. The agent is licensed under the MIT license.',
	'shell.about.warranty':
		'It comes with absolutely no warranty, to the extent permitted by applicable law.',
	'shell.about.license_link': 'License text',
	'shell.about.source_link': 'Source code',
	'shell.conn.ok': 'Hub online',
	'shell.conn.retrying': 'Reconnecting to the hub…',
	'shell.conn.offline': 'Hub unreachable',
	'shell.license': 'GNU Affero General Public License v3.0',
	'shell.source': 'Source',
	'shell.role.developer': 'Developer',
	'shell.role.owner': 'Owner',
	'shell.role.observer': 'Observer',

	'shell.ws.title': 'Workspaces',
	'shell.ws.choose': 'Choose a workspace',
	'shell.ws.switch': 'Switch workspace',
	'shell.ws.all': 'All workspaces',
	'shell.ws.suspended': 'Suspended',
	'shell.ws.suspended_banner':
		'This workspace is suspended by a hub admin. You can view it, but changes are turned off.',

	'shell.picker.title': 'Workspaces',
	'shell.picker.subtitle': 'Choose the workspace to open',
	'shell.picker.manage': 'Manage workspaces',
	'shell.picker.none': 'You are not in any workspace yet',
	'shell.picker.none_text': 'Ask a developer of your team for an invite link.',

	'shell.create.title': 'Create a workspace',
	'shell.create.subtitle': 'A workspace holds the sites, servers and people of one team or client.',
	'shell.create.name': 'Name',
	'shell.create.slug': 'Address (optional)',
	'shell.create.slug_help':
		'Used in links, for example /w/acme. Lower-case letters, digits and dashes; it cannot be changed later. Left empty, it is made from the name.',
	'shell.create.submit': 'Create workspace',

	'shell.noaccess.title': 'No access',
	'shell.noaccess.text':
		'This workspace does not exist, or you are not a member. Ask a developer of the workspace for an invite.',
	'shell.noaccess.admin': 'You are a hub admin, so you can add yourself to {name}.',
	'shell.noaccess.role': 'Your role',
	'shell.noaccess.add_me': 'Add me as a member',
	'shell.noaccess.logged': 'This is recorded in the workspace audit log.',
	'shell.noaccess.confirm':
		'Enter your password to join {name}. The members will see it in the audit log.',
	'shell.noaccess.back': 'All workspaces',
	'shell.notfound.title': 'Page not found',
	'shell.notfound.text':
		'This address does not lead anywhere. The link may be outdated or mistyped.',
	'shell.notfound.home': 'Go to overview',

	'shell.confirm.text': 'Enter your password to confirm this action.',
	'shell.confirm.password': 'Password',

	'shell.badge.one': '{n} problem',
	'shell.badge.other': '{n} problems',
	'shell.totp.title': 'Turn on two-factor sign-in',
	'shell.totp.text':
		'{name} requires two-factor sign-in. Turn it on in your account to open this workspace; your other workspaces work as usual.',
	'shell.totp.turn_on': 'Turn on two-factor sign-in'
};
