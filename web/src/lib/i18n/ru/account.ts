// Account page: profile, password, sessions, appearance.
export default {
	'account.title': 'Аккаунт',
	'account.subtitle': 'Профиль, сеансы входа и настройки отображения',
	'account.saved': 'Сохранено',

	'account.profile.title': 'Профиль',
	'account.profile.name': 'Имя',
	'account.profile.email': 'Эл. почта',
	'account.profile.tz': 'Часовой пояс',

	'account.password.title': 'Пароль',
	'account.password.text': 'После смены пароля все остальные устройства выйдут из аккаунта.',
	'account.password.current': 'Текущий пароль',
	'account.password.new': 'Новый пароль',
	'account.password.repeat': 'Повторите новый пароль',
	'account.password.rule': 'Не короче 10 символов.',
	'account.password.mismatch': 'Пароли не совпадают.',
	'account.password.wrong': 'Текущий пароль неверный.',
	'account.password.submit': 'Сменить пароль',
	'account.password.done': 'Пароль изменён. Остальные сеансы завершены.',

	'account.sessions.title': 'Сеансы',
	'account.sessions.text': 'Браузеры, в которых выполнен вход в ваш аккаунт.',
	'account.sessions.all': 'Выйти везде',
	'account.sessions.current': 'Этот браузер',
	'account.sessions.signed_in': 'вход {when}',
	'account.sessions.seen': 'активность',
	'account.sessions.revoke': 'Завершить',

	'account.appearance.title': 'Внешний вид',
	'account.appearance.density': 'Плотность',
	'account.appearance.comfortable': 'Обычная',
	'account.appearance.compact': 'Компактная',
	'account.appearance.density_help': 'Сохраняется только в этом браузере.',

	'account.totp.title': 'Двухфакторный вход',
	'account.totp.text':
		'После пароля спрашивает код из приложения-аутентификатора. Включение и выключение завершает сеансы на всех других устройствах.',
	'account.totp.on': 'Включён',
	'account.totp.off': 'Выключен',
	'account.totp.off_text': 'Аккаунт защищён только паролем.',
	'account.totp.since': 'с {date}',
	'account.totp.left.one': 'остался {n} код восстановления',
	'account.totp.left.few': 'осталось {n} кода восстановления',
	'account.totp.left.many': 'осталось {n} кодов восстановления',
	'account.totp.left.other': 'осталось {n} кода восстановления',
	'account.totp.enable': 'Включить',
	'account.totp.disable': 'Выключить',
	'account.totp.renew': 'Новые коды восстановления',
	'account.totp.enable_title': 'Включить двухфакторный вход',
	'account.totp.step_password': 'Введите пароль, чтобы начать.',
	'account.totp.step_scan':
		'Отсканируйте QR-код приложением-аутентификатором или введите секрет вручную, затем введите 6-значный код из приложения.',
	'account.totp.step_codes': 'Двухфакторный вход включён. Другие устройства вышли из аккаунта.',
	'account.totp.continue': 'Продолжить',
	'account.totp.qr_alt': 'QR-код для приложения-аутентификатора',
	'account.totp.secret': 'Секрет',
	'account.totp.codes_once':
		'Сохраните коды восстановления в надёжном месте: каждый код один раз позволяет войти без телефона. Они показываются только сейчас.',
	'account.totp.codes_label': 'Коды восстановления',
	'account.totp.download': 'Скачать',
	'account.totp.file_title': 'Коды восстановления Watchet',
	'account.totp.disable_title': 'Выключить двухфакторный вход?',
	'account.totp.disable_text':
		'Приложение-аутентификатор и коды восстановления перестанут работать, другие устройства выйдут из аккаунта.',
	'account.totp.renew_title': 'Новые коды восстановления',
	'account.totp.renew_text': 'Старые коды восстановления перестанут работать.',

	'account.tokens.title': 'API-токены',
	'account.tokens.text':
		'С ними ваши скрипты читают Watchet и меняют то, что вы разрешите. Токен работает в одном пространстве и не может больше, чем вы.',
	'account.tokens.create': 'Создать токен',
	'account.tokens.empty': 'Токенов пока нет.',
	'account.tokens.no_workspace':
		'Вы не состоите ни в одном пространстве, поэтому токену нечего открывать.',
	'account.tokens.kept.password.one':
		'Новый пароль не отзовёт ваш {n} API-токен. Отзовите его ниже, если больше ему не доверяете.',
	'account.tokens.kept.password.few':
		'Новый пароль не отзовёт ваши {n} API-токена. Отзовите ниже те, которым больше не доверяете.',
	'account.tokens.kept.password.many':
		'Новый пароль не отзовёт ваши {n} API-токенов. Отзовите ниже те, которым больше не доверяете.',
	'account.tokens.kept.password.other':
		'Новый пароль не отзовёт ваши {n} API-токена. Отзовите ниже те, которым больше не доверяете.',
	'account.tokens.kept.sessions.one': '«Выйти везде» не отзывает ваш {n} API-токен.',
	'account.tokens.kept.sessions.few': '«Выйти везде» не отзывает ваши {n} API-токена.',
	'account.tokens.kept.sessions.many': '«Выйти везде» не отзывает ваши {n} API-токенов.',
	'account.tokens.kept.sessions.other': '«Выйти везде» не отзывает ваши {n} API-токена.',
	'account.tokens.kept_unread.password': 'Новый пароль не отзывает ваши API-токены, если они есть.',
	'account.tokens.kept_unread.sessions':
		'«Выйти везде» не отзывает ваши API-токены, если они есть.',
	'account.tokens.copy': 'Скопировать токен',
	'account.tokens.create_title': 'Новый API-токен',
	'account.tokens.create_text': 'Токен показывается один раз, сразу после создания.',
	'account.tokens.name': 'Название',
	'account.tokens.name_help':
		'Что им пользуется, например «Скрипт деплоя». Это название видно в журнале аудита.',
	'account.tokens.workspace': 'Пространство',
	'account.tokens.lifetime': 'Срок действия',
	'account.tokens.days': '{n} дней',
	'account.tokens.forever': 'Без срока',
	'account.tokens.rights': 'Что он может менять',
	'account.tokens.rights_text':
		'Токен читает всё, что вы видите в этом пространстве. Меняет он только отмеченное здесь; ссылки для пингов и адреса каналов видны только с соответствующим правом.',
	'account.tokens.reads_only':
		'Токен сможет только читать: у вас нет прав что-либо менять в этом пространстве.',
	'account.tokens.perm.sites.manage':
		'Добавлять, менять, приостанавливать и проверять сайты и сертификаты',
	'account.tokens.perm.servers.manage': 'Добавлять и менять серверы',
	'account.tokens.perm.heartbeats.manage':
		'Добавлять, менять и приостанавливать cron-мониторы и видеть их ссылки для пингов',
	'account.tokens.perm.groups.manage': 'Создавать и переименовывать группы',
	'account.tokens.perm.maintenance.manage': 'Планировать, начинать и заканчивать окна обслуживания',
	'account.tokens.perm.status.manage': 'Менять статус-страницы и сообщения об инцидентах',
	'account.tokens.perm.errors.projects': 'Создавать и менять проекты ошибок',
	'account.tokens.perm.errors.triage': 'Закрывать, игнорировать и открывать ошибки заново',
	'account.tokens.perm.alerts.manage': 'Менять правила оповещений и подтверждать инциденты',
	'account.tokens.perm.backups.manage': 'Запускать задания бэкапов и менять их настройки',
	'account.tokens.delete': 'Может ещё и удалять в этих разделах',
	'account.tokens.delete_hint':
		'Без этого токен ничего не удалит, даже в отмеченных выше разделах.',
	'account.tokens.created_title': 'Токен создан',
	'account.tokens.once': 'Скопируйте токен сейчас: больше он показан не будет.',
	'account.tokens.try': 'Попробуйте: эта команда выводит список сайтов пространства.',
	'account.tokens.connect': 'Или подключите ИИ-ассистента. Для Claude Code:',
	'account.error.token_limit':
		'У вас уже 5 токенов в этом пространстве. Отзовите ненужный и попробуйте снова.',
	'account.field.not_allowed':
		'Ваши права в этом пространстве изменились. Закройте окно и откройте его снова.'
};
