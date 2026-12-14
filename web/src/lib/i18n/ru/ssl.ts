// Экран SSL: /w/[slug]/ssl.
export default {
	'ssl.title': 'SSL-сертификаты',
	'ssl.count.one': '{n} сертификат',
	'ssl.count.few': '{n} сертификата',
	'ssl.count.many': '{n} сертификатов',
	'ssl.count.other': '{n} сертификата',
	'ssl.attention.one': '{n} сертификат требует внимания',
	'ssl.attention.few': '{n} сертификата требуют внимания',
	'ssl.attention.many': '{n} сертификатов требуют внимания',
	'ssl.attention.other': '{n} сертификата требуют внимания',
	'ssl.add': 'Добавить хост',
	'ssl.days.one': '{n} день',
	'ssl.days.few': '{n} дня',
	'ssl.days.many': '{n} дней',
	'ssl.days.other': '{n} дня',
	'ssl.standalone': 'Отдельный хост',
	'ssl.disabled': 'Отключён',
	'ssl.stale': 'Устарело, последний успех {ago}',
	'ssl.chain': 'Цепочка',
	'ssl.hostname': 'Имя хоста',
	'ssl.ok': 'в порядке',
	'ssl.not_ok': 'ошибка',

	'ssl.state.pending': 'Ожидание',
	'ssl.state.error': 'Недоступен',
	'ssl.state.expired': 'Истёк',
	'ssl.state.invalid': 'Недействителен',
	'ssl.state.expiring': 'Истекает',
	'ssl.state.ok': 'Действителен',

	'ssl.col.state': 'Состояние',
	'ssl.col.host': 'Хост',
	'ssl.col.issuer': 'Издатель',
	'ssl.col.valid_to': 'Действует до',
	'ssl.col.days_left': 'Осталось',
	'ssl.col.chain_host': 'Цепочка, хост',
	'ssl.col.checked': 'Проверен',
	'ssl.col.error': 'Ошибка',

	'ssl.action.recheck': 'Перепроверить',

	'ssl.filter.search': 'Поиск по хосту или сайту',
	'ssl.filter.state': 'Состояние',
	'ssl.filter.all': 'Все',
	'ssl.filter.none': 'Под фильтр не подходит ни один сертификат.',

	'ssl.empty.title': 'Сертификатов пока нет',
	'ssl.empty.text':
		'Здесь появятся сертификаты https-сайтов. Добавьте хост, чтобы следить за ним без сайта.',

	'ssl.form.add_title': 'Добавить хост',
	'ssl.form.edit_title': 'Изменить {host}',
	'ssl.form.host': 'Хост',
	'ssl.form.host_hint': 'Домен или IP. Нелатинские имена в punycode.',
	'ssl.form.port': 'Порт',
	'ssl.form.enabled': 'Включён',
	'ssl.form.enabled_hint': 'Проверяется каждые 12 часов.',
	'ssl.form.mute_attached':
		'Сертификат принадлежит сайту: уведомления выключены, пока заглушены все его сайты.',

	'ssl.delete.title': 'Удалить {host}?',
	'ssl.delete.text': 'Хост больше не проверяется. Открытые инциденты закрываются.',
	'ssl.delete.confirm': 'Удалить хост',

	'ssl.detail.subject': 'Субъект',
	'ssl.detail.valid_from': 'Действует с',
	'ssl.detail.last_ok': 'Последняя успешная проверка',
	'ssl.detail.serial': 'Серийный номер',
	'ssl.detail.sans': 'Имена в сертификате ({n})',
	'ssl.detail.sites': 'Сайты'
};
