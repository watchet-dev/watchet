package alerttext

import "strings"

// phrases are the titles of one alert kind: {name} is the source, {detail} its sub-object.
type phrases struct {
	problem, recovery, notice text
	down                      bool // a recovery reads "was down" rather than "lasted"
}

var fallback = phrases{
	problem:  text{"{name}: {kind}", "{name}: {kind}"},
	recovery: text{"{name}: resolved", "{name}: решено"},
	notice:   text{"{name}: {kind}", "{name}: {kind}"},
}

func phrasesOf(kind string) phrases {
	k, ok := kinds[kind]
	if !ok {
		return fallback
	}
	for _, p := range []struct{ value, or *text }{
		{&k.problem, &fallback.problem}, {&k.recovery, &fallback.recovery}, {&k.notice, &k.problem},
	} {
		if *p.value == (text{}) {
			*p.value = *p.or
		}
	}
	return k
}

func notice(en, ru string) phrases { return phrases{notice: text{en, ru}} }

var channelFailing = phrases{
	problem:  text{"Channel {name} does not deliver messages", "Канал {name} не доставляет сообщения"},
	recovery: text{"Channel {name} delivers again", "Канал {name} снова доставляет сообщения"},
}

var kinds = map[string]phrases{
	"site_down": {
		problem: text{"{name} is down", "{name} не отвечает"}, recovery: text{"{name} is up again", "{name} снова работает"},
		down: true,
	},
	"site_degraded": {
		problem:  text{"{name} is slow", "{name} отвечает медленно"},
		recovery: text{"{name} is fast again", "{name} снова отвечает быстро"},
	},
	"ssl_expiry": {
		problem:  text{"Certificate of {name} expires soon", "Сертификат {name} скоро истекает"},
		recovery: text{"Certificate of {name} renewed", "Сертификат {name} обновлён"},
	},
	"ssl_invalid": {
		problem:  text{"Certificate of {name} is invalid", "Сертификат {name} недействителен"},
		recovery: text{"Certificate of {name} is valid again", "Сертификат {name} снова действителен"},
	},
	"ssl_unreachable": {
		problem:  text{"Cannot reach {name} to check its certificate", "Не удаётся подключиться к {name} для проверки сертификата"},
		recovery: text{"{name} is reachable again", "{name} снова доступен"},
	},
	"domain_expiry": {
		problem:  text{"Domain registration of {name} expires soon", "Регистрация домена {name} скоро истекает"},
		recovery: text{"Domain registration of {name} renewed", "Регистрация домена {name} продлена"},
	},
	"heartbeat_down": {
		problem:  text{"{name} is down", "{name}: задача не отработала"},
		recovery: text{"{name} is up again", "{name}: задача снова работает"},
		down:     true,
	},
	"server_offline": {
		problem: text{"{name} is offline", "{name} не на связи"}, recovery: text{"{name} is back online", "{name} снова на связи"},
		down: true,
	},
	"cpu": {
		problem:  text{"High CPU load on {name}", "Высокая загрузка CPU на {name}"},
		recovery: text{"CPU load on {name} is normal again", "Загрузка CPU на {name} снова в норме"},
	},
	"mem": {
		problem:  text{"Low memory on {name}", "Мало памяти на {name}"},
		recovery: text{"Memory on {name} is normal again", "Память на {name} снова в норме"},
	},
	"swap": {
		problem:  text{"High swap use on {name}", "Высокое использование swap на {name}"},
		recovery: text{"Swap use on {name} is normal again", "Использование swap на {name} снова в норме"},
	},
	"disk": {
		problem:  text{"Disk almost full on {name}", "Диск почти заполнен на {name}"},
		recovery: text{"Disk space on {name} is normal again", "Место на дисках {name} снова в норме"},
	},
	"load": {
		problem:  text{"High load on {name}", "Высокая нагрузка на {name}"},
		recovery: text{"Load on {name} is normal again", "Нагрузка на {name} снова в норме"},
	},
	"cpu_temp": {
		problem:  text{"CPU overheating on {name}", "Процессор перегревается на {name}"},
		recovery: text{"CPU temperature on {name} is normal again", "Температура процессора на {name} снова в норме"},
	},
	"disk_temp": {
		problem:  text{"Disk {detail} overheating on {name}", "Диск {detail} перегревается на {name}"},
		recovery: text{"Temperature of disk {detail} on {name} is normal again", "Температура диска {detail} на {name} снова в норме"},
	},
	"container_down": {
		problem:  text{"Container {detail} stopped on {name}", "Контейнер {detail} остановлен на {name}"},
		recovery: text{"Container {detail} on {name} is running again", "Контейнер {detail} на {name} снова работает"},
		down:     true,
	},
	"backup_failed": {
		problem:  text{"Backup {name} failed", "Бэкап {name} не удался"},
		recovery: text{"Backup {name} works again", "Бэкап {name} снова выполняется"},
	},
	"backup_missed": {
		problem:  text{"Backup {name} missed its schedule", "Бэкап {name} пропустил расписание"},
		recovery: text{"Backup {name} runs on schedule again", "Бэкап {name} снова идёт по расписанию"},
	},
	"backup_check_failed": {
		problem:  text{"Backup check of {name} failed", "Проверка бэкапов {name} не прошла"},
		recovery: text{"Backup check of {name} passes again", "Проверка бэкапов {name} снова проходит"},
	},
	"backup_repository_missing": {
		problem:  text{"The backups of {name} are missing from their storage", "Бэкапов {name} нет в их хранилище"},
		recovery: text{"The backups of {name} are in their storage again", "Бэкапы {name} снова в их хранилище"},
	},
	"backup_maintenance_failed": {
		problem:  text{"Backup maintenance of {name} failed", "Обслуживание бэкапов {name} не удалось"},
		recovery: text{"Backup maintenance of {name} works again", "Обслуживание бэкапов {name} снова проходит"},
	},
	"backup_target_low": {
		problem:  text{"Backup storage of {name} is running low", "Заканчивается место в хранилище бэкапов {name}"},
		recovery: text{"Backup storage of {name} has room again", "В хранилище бэкапов {name} снова достаточно места"},
	},
	"backup_storage_low": {
		problem:  text{"Backup storage is running low", "Заканчивается место для бэкапов"},
		recovery: text{"Backup storage has room again", "Места для бэкапов снова достаточно"},
	},
	"backup_bucket_unversioned": {
		problem:  text{"The hub backup bucket lost its versioning", "В бакете бэкапов хаба выключено версионирование"},
		recovery: text{"The hub backup bucket has versioning again", "В бакете бэкапов хаба снова включено версионирование"},
	},
	"channel_failing":     channelFailing,
	"hub_channel_failing": channelFailing,
	"selfbackup_failed": {
		problem:  text{"The hub's own backup failed", "Бэкап самого хаба не удался"},
		recovery: text{"The hub's own backup works again", "Бэкап самого хаба снова выполняется"},
	},
	hubHealth: {
		problem:  text{"The hub has a problem", "Проблема в работе хаба"},
		recovery: text{"The hub works normally again", "Хаб снова работает нормально"},
	},
	"error_spike": {
		problem:  text{"Spike of an error in {name}", "Всплеск ошибки в {name}"},
		recovery: text{"The error spike in {name} is over", "Всплеск ошибки в {name} закончился"},
	},
	"error_new_issue":              notice("New error in {name}", "Новая ошибка в {name}"),
	"error_regression":             notice("Error came back in {name}", "Ошибка вернулась в {name}"),
	"backup_unexpected_delete":     notice("Unexpected backup deletion in {name}", "Неожиданное удаление бэкапов в {name}"),
	"backup_mass_delete":           notice("Mass backup deletion in {name}", "Массовое удаление бэкапов в {name}"),
	"backup_large_cleanup_allowed": notice("Large cleanup of {name} allowed", "Разрешена большая очистка {name}"),
	"backup_retention_lowered":     notice("Retention of {name} lowered", "Срок хранения {name} уменьшен"),
	"backup_read_access":           notice("Read access to the backups of {name}", "Доступ на чтение бэкапов {name}"),
	"backup_shrunk":                notice("Dump of {name} shrank", "Дамп {name} уменьшился"),
	"backup_source_removed":        notice("Backup {name} stopped: its source is gone", "Бэкап {name} остановился: источник пропал"),
	"backup_files_damaged":         notice("Damaged backup files of {name}", "Повреждены файлы бэкапов {name}"),
	"alert_flood":                  notice("Too many alerts about {name}", "Слишком много оповещений о {name}"),
	"backup_target_proposed":       notice("Backup storage change proposed in {name}", "Предложена смена хранилища бэкапов в {name}"),
	"backup_target_approved":       notice("Backup storage change approved in {name}", "Одобрена смена хранилища бэкапов в {name}"),
	"backup_target_cancelled":      notice("Backup storage change cancelled in {name}", "Отменена смена хранилища бэкапов в {name}"),
	"backup_target_applied":        notice("Backup storage changed in {name}", "Хранилище бэкапов сменилось в {name}"),
	"backup_target_key_replaced":   notice("Access key of the backup storage replaced in {name}", "Заменён ключ доступа к хранилищу бэкапов в {name}"),
	"backup_target_failed":         notice("Backup storage change does not apply in {name}", "Смена хранилища бэкапов не применяется в {name}"),
	"backup_target_review":         notice("A backup storage change waits for approval", "Смена хранилища бэкапов ждёт одобрения"),
	"workspace_admin_joined":       notice("Hub admin joined {name}", "Администратор хаба вошёл в {name}"),
	"workspace_owner_changed":      notice("Owner change in {name}", "Смена владельца в {name}"),
}

const hubHealth = "hub_health"

// componentHealth words hub_health about one component of the hub, components names those.
var componentHealth = phrases{
	problem:  text{"The hub has a problem: {detail}", "Проблема в работе хаба: {detail}"},
	recovery: text{"The hub's problem is over: {detail}", "Проблема в работе хаба устранена: {detail}"},
}

var hubJob = text{"background job {name}", "фоновая задача {name}"}

var components = map[string]text{
	"checks":           {"site checks", "проверки сайтов"},
	"database":         {"database writes", "запись в базу данных"},
	"db_integrity":     {"database integrity", "целостность базы данных"},
	"disk":             {"disk space", "место на диске"},
	"egress_addresses": {"list of the hub's own addresses", "список собственных адресов хаба"},
	"maintenance":      {"hourly cleanup", "ежечасная очистка"},
	"metrics_rollup":   {"processing of server metrics", "обработка метрик серверов"},
	"name_servers":     {"name lookups (DNS)", "поиск адресов по именам (DNS)"},
	"network":          {"internet connection", "подключение к интернету"},
}

// componentName words a component or a background job of the hub; an unknown one stays as it came.
func (l Locale) componentName(raw string) (string, bool) {
	if name, ok := components[raw]; ok {
		return l.t(name), true
	}
	if job, ok := strings.CutPrefix(raw, "job:"); ok {
		return l.t(hubJob, "name", job), true
	}
	return raw, false
}
