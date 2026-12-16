// Экраны cron-мониторов: /w/[slug]/heartbeats и /w/[slug]/heartbeats/[id].
export default {
	'heartbeats.title': 'Cron-мониторы',
	'heartbeats.count.one': '{n} монитор',
	'heartbeats.count.few': '{n} монитора',
	'heartbeats.count.many': '{n} мониторов',
	'heartbeats.count.other': '{n} монитора',
	'heartbeats.add': 'Добавить монитор',
	'heartbeats.dismiss': 'Скрыть',
	'heartbeats.for': '{d}',
	'heartbeats.never': 'Пингов ещё не было',
	'heartbeats.empty.title': 'Мониторов пока нет',
	'heartbeats.empty.text':
		'Монитор следит за cron-задачей, обработчиком очереди или скриптом бэкапа: задача вызывает его ссылку при каждом запуске, а пропущенный или упавший запуск открывает инцидент.',

	'heartbeats.status.new': 'Ждёт пинга',
	'heartbeats.status.up': 'Работает',
	'heartbeats.status.down': 'Не отработал',
	'heartbeats.status.paused': 'На паузе',

	'heartbeats.kind.success': 'Успех',
	'heartbeats.kind.start': 'Старт',
	'heartbeats.kind.fail': 'Ошибка',

	'heartbeats.unit.m': '{n} мин',
	'heartbeats.unit.h': '{n} ч',
	'heartbeats.unit.d': '{n} дн',
	'heartbeats.schedule.every': 'раз в {span}',

	'heartbeats.col.status': 'Статус',
	'heartbeats.col.name': 'Монитор',
	'heartbeats.col.schedule': 'Расписание',
	'heartbeats.col.last_ping': 'Последний пинг',
	'heartbeats.col.due': 'Следующий пинг',
	'heartbeats.col.uptime': 'Аптайм 30 дн',

	'heartbeats.meta.grace': 'запас {span}',
	'heartbeats.meta.last_ping': 'последний пинг: {kind}, {ago}',
	'heartbeats.meta.no_ping': 'пингов ещё не было',
	'heartbeats.meta.next': 'следующий пинг: {when}',

	'heartbeats.banner.paused':
		'На паузе: пинги записываются, но ничего не проверяется и инциденты не открываются.',
	'heartbeats.banner.waiting': 'Ждём первый пинг. До него ничего не проверяется.',
	'heartbeats.banner.down': 'Не отработал с {since}. Следующий успешный пинг закроет инцидент.',
	'heartbeats.banner.running': 'Запуск начался {ago} и ещё не отчитался.',
	'heartbeats.banner.running_until':
		'Запуск начался {ago}. Если пинга не будет до {deadline}, монитор перейдёт в «Не отработал».',

	'heartbeats.uptime.24h': 'Аптайм 24 ч',
	'heartbeats.uptime.7d': 'Аптайм 7 дн',
	'heartbeats.uptime.30d': 'Аптайм 30 дн',
	'heartbeats.uptime.none': 'Проверок ещё не было',
	'heartbeats.stats.duration': 'Последний запуск',
	'heartbeats.stats.duration_none': 'Отправляйте /start, чтобы измерять запуски',

	'heartbeats.url.title': 'Ссылка для пинга',
	'heartbeats.url.help':
		'Вызывайте эту ссылку, когда задача завершилась успешно (GET, POST или HEAD). Храните её в секрете: любой, у кого она есть, может отчитываться о запусках.',
	'heartbeats.url.start': 'Запуск начался',
	'heartbeats.url.fail': 'Запуск упал',
	'heartbeats.url.crontab': 'Строка для crontab',
	'heartbeats.url.rid':
		'Добавьте ?rid=<id запуска>, чтобы различать параллельные запуски и чтобы повторный пинг учитывался один раз.',
	'heartbeats.url.regenerate': 'Сменить ссылку',
	'heartbeats.url.regenerate_title': 'Сменить ссылку для пинга монитора {name}?',
	'heartbeats.url.regenerate_text':
		'Текущая ссылка сразу перестанет работать. Всем задачам, которые её вызывают, нужна будет новая.',

	'heartbeats.action.pause': 'Пауза',
	'heartbeats.action.resume': 'Возобновить',

	'heartbeats.pings.title': 'Пинги',
	'heartbeats.pings.empty': 'Пингов ещё не было.',
	'heartbeats.pings.time': 'Время',
	'heartbeats.pings.kind': 'Тип',
	'heartbeats.pings.duration': 'Длительность',
	'heartbeats.pings.rid': 'Id запуска',
	'heartbeats.pings.ip': 'Откуда',
	'heartbeats.pings.body': 'Тело',
	'heartbeats.pings.more': 'Показать ещё',

	'heartbeats.form.add_title': 'Новый монитор',
	'heartbeats.form.edit_title': 'Изменить монитор',
	'heartbeats.form.name': 'Название',
	'heartbeats.form.name_help': 'Что запускается, например «Ночной бэкап базы».',
	'heartbeats.form.schedule': 'Расписание',
	'heartbeats.form.kind_period': 'Период',
	'heartbeats.form.kind_cron': 'Cron',
	'heartbeats.form.period': 'Период',
	'heartbeats.form.period_help':
		'Следующий пинг ожидается через один период после последнего успешного.',
	'heartbeats.form.cron': 'Cron-выражение',
	'heartbeats.form.cron_help': 'Пять полей: минута, час, день месяца, месяц, день недели.',
	'heartbeats.form.time_zone': 'Часовой пояс',
	'heartbeats.form.next_runs': 'Ближайшие запуски ({tz})',
	'heartbeats.form.grace': 'Запас времени',
	'heartbeats.form.grace_help':
		'Насколько пинг может опоздать, прежде чем монитор перейдёт в «Не отработал». Начатый запуск тоже должен уложиться в этот срок.',
	'heartbeats.form.unit': 'Единица',
	'heartbeats.form.unit_m': 'минуты',
	'heartbeats.form.unit_h': 'часы',
	'heartbeats.form.unit_d': 'дни',

	'heartbeats.field.out_of_range': 'От 1 минуты до 31 дня',

	'heartbeats.error.quota_exceeded':
		'В рабочем пространстве достигнут лимит мониторов. Попросите администратора хаба его поднять.',

	'heartbeats.delete.title': 'Удалить {name}?',
	'heartbeats.delete.text':
		'Ссылка для пинга перестанет работать, история удалится, открытые инциденты закроются.',
	'heartbeats.delete.confirm': 'Удалить монитор'
};
