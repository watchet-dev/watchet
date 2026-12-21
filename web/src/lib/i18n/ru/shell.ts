// App shell: sidebar, workspace picker, "No access", confirm-password dialog.
export default {
	'shell.skip': 'Перейти к содержимому',
	'shell.sidebar': 'Боковая панель',
	'shell.nav': 'Основное меню',
	'shell.collapse': 'Свернуть панель',
	'shell.expand': 'Развернуть панель',
	'shell.menu': 'Открыть меню',
	'shell.language': 'Язык',
	'shell.user_menu': 'Меню аккаунта',
	'shell.account': 'Аккаунт',
	'shell.sign_out': 'Выйти',
	'shell.about': 'О программе',
	'shell.about.copyright': '© 2026 The Watchet authors',
	'shell.about.license':
		'Watchet является свободной программой: её можно распространять и изменять на условиях GNU Affero General Public License версии 3. Агент распространяется по лицензии MIT.',
	'shell.about.warranty':
		'Программа поставляется без каких-либо гарантий в пределах, допустимых применимым законом.',
	'shell.about.license_link': 'Текст лицензии',
	'shell.about.source_link': 'Исходный код',
	'shell.conn.ok': 'Хаб на связи',
	'shell.conn.retrying': 'Переподключение к хабу…',
	'shell.conn.offline': 'Хаб недоступен',
	'shell.license': 'GNU Affero General Public License v3.0',
	'shell.source': 'Исходный код',
	'shell.role.developer': 'Разработчик',
	'shell.role.owner': 'Владелец',
	'shell.role.observer': 'Наблюдатель',

	'shell.ws.title': 'Пространства',
	'shell.ws.choose': 'Выберите пространство',
	'shell.ws.switch': 'Сменить пространство',
	'shell.ws.all': 'Все пространства',
	'shell.ws.suspended': 'Приостановлено',
	'shell.ws.suspended_banner':
		'Администратор хаба приостановил это пространство. Просматривать его можно, изменения отключены.',

	'shell.picker.title': 'Пространства',
	'shell.picker.subtitle': 'Выберите, какое пространство открыть',
	'shell.picker.manage': 'Управление пространствами',
	'shell.picker.none': 'Вы пока не состоите ни в одном пространстве',
	'shell.picker.none_text': 'Попросите разработчика вашей команды прислать ссылку-приглашение.',

	'shell.create.title': 'Новое пространство',
	'shell.create.subtitle':
		'В пространстве хранятся сайты, серверы и участники одной команды или клиента.',
	'shell.create.name': 'Название',
	'shell.create.slug': 'Адрес (необязательно)',
	'shell.create.slug_help':
		'Используется в ссылках, например /w/acme. Строчные латинские буквы, цифры и дефисы; изменить потом нельзя. Если оставить пустым, адрес получится из названия.',
	'shell.create.submit': 'Создать пространство',

	'shell.noaccess.title': 'Нет доступа',
	'shell.noaccess.text':
		'Такого пространства нет, или вы не его участник. Попросите приглашение у разработчика этого пространства.',
	'shell.noaccess.admin': 'Вы администратор хаба и можете добавить себя в {name}.',
	'shell.noaccess.role': 'Ваша роль',
	'shell.noaccess.add_me': 'Добавить меня в участники',
	'shell.noaccess.logged': 'Это попадёт в журнал аудита пространства.',
	'shell.noaccess.confirm':
		'Введите пароль, чтобы вступить в {name}. Участники увидят это в журнале аудита.',
	'shell.noaccess.back': 'Все пространства',
	'shell.notfound.title': 'Страница не найдена',
	'shell.notfound.text':
		'По этому адресу ничего нет. Возможно, ссылка устарела или в ней опечатка.',
	'shell.notfound.home': 'На главную',

	'shell.confirm.text': 'Введите пароль, чтобы подтвердить действие.',
	'shell.confirm.password': 'Пароль',

	'shell.badge.one': '{n} проблема',
	'shell.badge.few': '{n} проблемы',
	'shell.badge.many': '{n} проблем',
	'shell.badge.other': '{n} проблемы',
	'shell.totp.title': 'Включите двухфакторный вход',
	'shell.totp.text':
		'Пространство {name} требует двухфакторный вход. Включите его в своём аккаунте, чтобы открыть это пространство; остальные пространства работают как обычно.',
	'shell.totp.turn_on': 'Включить двухфакторный вход'
};
