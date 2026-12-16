// Heartbeats screens: /w/[slug]/heartbeats and /w/[slug]/heartbeats/[id].
export default {
	'heartbeats.title': 'Heartbeats',
	'heartbeats.count.one': '{n} heartbeat',
	'heartbeats.count.other': '{n} heartbeats',
	'heartbeats.add': 'Add heartbeat',
	'heartbeats.dismiss': 'Dismiss',
	'heartbeats.for': 'for {d}',
	'heartbeats.never': 'No ping yet',
	'heartbeats.empty.title': 'No heartbeats yet',
	'heartbeats.empty.text':
		'A heartbeat watches a cron job, a queue worker or a backup script: the job calls its URL on every run, and a missed or failed run opens an incident.',

	'heartbeats.status.new': 'Waiting',
	'heartbeats.status.up': 'Up',
	'heartbeats.status.down': 'Down',
	'heartbeats.status.paused': 'Paused',

	'heartbeats.kind.success': 'Success',
	'heartbeats.kind.start': 'Start',
	'heartbeats.kind.fail': 'Failure',

	'heartbeats.unit.m': '{n} min',
	'heartbeats.unit.h': '{n} h',
	'heartbeats.unit.d': '{n} d',
	'heartbeats.schedule.every': 'every {span}',

	'heartbeats.col.status': 'Status',
	'heartbeats.col.name': 'Heartbeat',
	'heartbeats.col.schedule': 'Schedule',
	'heartbeats.col.last_ping': 'Last ping',
	'heartbeats.col.due': 'Next ping',
	'heartbeats.col.uptime': 'Uptime 30 d',

	'heartbeats.meta.grace': 'grace {span}',
	'heartbeats.meta.last_ping': 'last ping: {kind}, {ago}',
	'heartbeats.meta.no_ping': 'no ping yet',
	'heartbeats.meta.next': 'next ping: {when}',

	'heartbeats.banner.paused':
		'Paused: pings are still recorded, but nothing is checked and no incident opens.',
	'heartbeats.banner.waiting': 'Waiting for the first ping. Nothing is checked until it arrives.',
	'heartbeats.banner.down': 'Down since {since}. The next successful ping resolves the incident.',
	'heartbeats.banner.running': 'A run started {ago} and has not reported yet.',
	'heartbeats.banner.running_until':
		'A run started {ago}. Without a ping by {deadline} the heartbeat goes down.',

	'heartbeats.uptime.24h': 'Uptime 24 h',
	'heartbeats.uptime.7d': 'Uptime 7 d',
	'heartbeats.uptime.30d': 'Uptime 30 d',
	'heartbeats.uptime.none': 'Nothing checked yet',
	'heartbeats.stats.duration': 'Last run',
	'heartbeats.stats.duration_none': 'Send /start to measure runs',

	'heartbeats.url.title': 'Ping URL',
	'heartbeats.url.help':
		'Call this URL when the job succeeds (GET, POST or HEAD). Keep it secret: anyone with it can report runs.',
	'heartbeats.url.start': 'Run started',
	'heartbeats.url.fail': 'Run failed',
	'heartbeats.url.crontab': 'Crontab line',
	'heartbeats.url.rid':
		'Add ?rid=<run id> to tell overlapping runs apart and to make a retried ping count once.',
	'heartbeats.url.regenerate': 'Regenerate URL',
	'heartbeats.url.regenerate_title': 'Regenerate the ping URL of {name}?',
	'heartbeats.url.regenerate_text':
		'The current URL stops working at once. Every job that pings it must get the new one.',

	'heartbeats.action.pause': 'Pause',
	'heartbeats.action.resume': 'Resume',

	'heartbeats.pings.title': 'Pings',
	'heartbeats.pings.empty': 'No pings yet.',
	'heartbeats.pings.time': 'Time',
	'heartbeats.pings.kind': 'Kind',
	'heartbeats.pings.duration': 'Run time',
	'heartbeats.pings.rid': 'Run id',
	'heartbeats.pings.ip': 'From',
	'heartbeats.pings.body': 'Body',
	'heartbeats.pings.more': 'Show more',

	'heartbeats.form.add_title': 'Add heartbeat',
	'heartbeats.form.edit_title': 'Edit heartbeat',
	'heartbeats.form.name': 'Name',
	'heartbeats.form.name_help': 'What runs, for example "Nightly database backup".',
	'heartbeats.form.schedule': 'Schedule',
	'heartbeats.form.kind_period': 'Every',
	'heartbeats.form.kind_cron': 'Cron',
	'heartbeats.form.period': 'Period',
	'heartbeats.form.period_help': 'The next ping is due one period after the last successful one.',
	'heartbeats.form.cron': 'Cron expression',
	'heartbeats.form.cron_help': 'Five fields: minute, hour, day of month, month, day of week.',
	'heartbeats.form.time_zone': 'Time zone',
	'heartbeats.form.next_runs': 'Next runs ({tz})',
	'heartbeats.form.grace': 'Grace',
	'heartbeats.form.grace_help':
		'How late a ping may be before the heartbeat goes down. A started run must also finish within it.',
	'heartbeats.form.unit': 'Unit',
	'heartbeats.form.unit_m': 'minutes',
	'heartbeats.form.unit_h': 'hours',
	'heartbeats.form.unit_d': 'days',

	'heartbeats.field.out_of_range': 'Between 1 minute and 31 days',

	'heartbeats.error.quota_exceeded':
		'This workspace has reached its heartbeat limit. Ask the hub admin to raise it.',

	'heartbeats.delete.title': 'Delete {name}?',
	'heartbeats.delete.text':
		'Its ping URL stops working, its history is deleted and its open incidents are resolved.',
	'heartbeats.delete.confirm': 'Delete heartbeat'
};
