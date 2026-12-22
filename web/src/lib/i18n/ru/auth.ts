// Sign-in screen.
export default {
	'auth.login.title': 'Вход',
	'auth.login.email': 'Эл. почта',
	'auth.login.password': 'Пароль',
	'auth.login.submit': 'Войти',
	'auth.login.submitting': 'Входим…',
	'auth.login.invalid': 'Неверная почта или пароль.',
	'auth.login.no_account':
		'Нет аккаунта? Попросите приглашение у администратора хаба или разработчика пространства.',
	// Accepting an invite (/invite#<token>).
	'auth.invite.title': 'Приглашение',
	'auth.invite.to_workspace': '{inviter} приглашает вас в {name}, роль: {role}.',
	'auth.invite.to_new':
		'{inviter} приглашает вас создать своё пространство на этом хабе. Вы станете его владельцем.',
	'auth.invite.to_owner':
		'Администратор хаба {inviter} приглашает вас стать владельцем пространства {name}. Текущий владелец, если он есть, останется разработчиком.',
	'auth.invite.ws_name': 'Название пространства',
	'auth.invite.ws_slug': 'Адрес',
	'auth.invite.ws_slug_help':
		'Часть адреса пространства: a-z, 0-9 и дефисы. Изменить потом нельзя.',
	'auth.invite.for': 'Для {email}. Действует до {date}.',
	'auth.invite.invalid':
		'Ссылка-приглашение недействительна или истекла. Попросите отправителя прислать новую.',
	'auth.invite.missing':
		'В этой вкладке нет приглашения. Откройте ссылку из приглашения ещё раз, она действует до истечения срока.',
	'auth.invite.home': 'Перейти в Watchet',
	'auth.invite.name': 'Ваше имя',
	'auth.invite.repeat': 'Повторите пароль',
	'auth.invite.create': 'Создать аккаунт и войти',
	'auth.invite.have_account': 'Уже есть аккаунт?',
	'auth.invite.exists': 'У вас уже есть аккаунт. Войдите, чтобы принять приглашение.',
	'auth.invite.mismatch': 'Приглашение для {email}, а вы вошли как {me}.',
	'auth.invite.sign_out': 'Выйти',
	'auth.invite.join': 'Присоединиться',
	'auth.error.invite_email_mismatch': 'Приглашение выписано на другую почту.',
	'auth.field.taken': 'Этот адрес занят. Выберите другой.',
	// The code step of a sign-in with two-factor sign-in on.
	'auth.login.code_title': 'Двухфакторный вход',
	'auth.login.code_text':
		'Введите код из приложения-аутентификатора. Нет доступа к телефону? Введите один из кодов восстановления.',
	'auth.login.verify': 'Подтвердить',
	'auth.login.verifying': 'Проверяем…',
	'auth.login.back': 'Назад',
	'auth.login.code_invalid':
		'Неверный код. Введите текущий код из приложения или неиспользованный код восстановления.',
	'auth.login.code_wait':
		'Слишком много попыток. Повторите через {s} с или введите код восстановления.',
	'auth.login.code_expired': 'Время входа истекло. Введите пароль ещё раз.'
};
