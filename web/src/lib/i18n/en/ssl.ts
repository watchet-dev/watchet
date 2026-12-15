// SSL screen: /w/[slug]/ssl.
export default {
	'ssl.title': 'SSL certificates',
	'ssl.count.one': '{n} certificate',
	'ssl.count.other': '{n} certificates',
	'ssl.attention.one': '{n} certificate needs attention',
	'ssl.attention.other': '{n} certificates need attention',
	'ssl.add': 'Add host',
	'ssl.days.one': '{n} day',
	'ssl.days.other': '{n} days',
	'ssl.standalone': 'Standalone host',
	'ssl.disabled': 'Disabled',
	'ssl.stale': 'Stale, last OK {ago}',
	'ssl.chain': 'Chain',
	'ssl.hostname': 'Hostname',
	'ssl.ok': 'OK',
	'ssl.not_ok': 'not OK',

	'ssl.state.pending': 'Pending',
	'ssl.state.error': 'Unreachable',
	'ssl.state.expired': 'Expired',
	'ssl.state.invalid': 'Invalid',
	'ssl.state.expiring': 'Expiring',
	'ssl.state.ok': 'Valid',

	'ssl.col.state': 'State',
	'ssl.col.host': 'Host',
	'ssl.col.issuer': 'Issuer',
	'ssl.col.valid_to': 'Valid to',
	'ssl.col.days_left': 'Days left',
	'ssl.col.chain_host': 'Chain, host',
	'ssl.col.checked': 'Checked',
	'ssl.col.error': 'Error',

	'ssl.action.recheck': 'Recheck',

	'ssl.filter.search': 'Filter by host or site',
	'ssl.filter.state': 'State',
	'ssl.filter.all': 'All',
	'ssl.filter.none': 'No certificates match the filter.',

	'ssl.empty.title': 'No certificates yet',
	'ssl.empty.text':
		'Certificates of https sites appear here. Add a host to watch one without a site.',

	'ssl.form.add_title': 'Add host',
	'ssl.form.edit_title': 'Edit {host}',
	'ssl.form.host': 'Host',
	'ssl.form.host_hint': 'A domain name or IP. Non-ASCII names in punycode.',
	'ssl.form.port': 'Port',
	'ssl.form.enabled': 'Enabled',
	'ssl.form.enabled_hint': 'Checked every 12 hours.',
	'ssl.form.mute_attached':
		'This certificate belongs to a site: it is muted while all its sites are.',

	'ssl.delete.title': 'Delete {host}?',
	'ssl.delete.text': 'The host is no longer checked. Open incidents are resolved.',
	'ssl.delete.confirm': 'Delete host',

	'ssl.detail.subject': 'Subject',
	'ssl.detail.valid_from': 'Valid from',
	'ssl.detail.last_ok': 'Last good check',
	'ssl.detail.serial': 'Serial number',
	'ssl.detail.sans': 'Names in the certificate ({n})',
	'ssl.detail.sites': 'Sites'
};
