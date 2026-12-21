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
	'account.totp.renew_text': 'Старые коды восстановления перестанут работать.'
};
