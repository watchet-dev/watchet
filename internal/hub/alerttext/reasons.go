package alerttext

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// class says how a reason shows in a message.
type class int

const (
	shown   class = iota // a line of the message
	quiet                // a recovery reason that only repeats the title: left out
	closing              // a resolve that is no recovery: the title says the alert closed
)

type reasonRule struct {
	re     *regexp.Regexp
	class  class
	render func(l Locale, m []string) string
}

// reason translates a reason the features word in English (S9-MSG-3); unknown text stays as it came.
func (l Locale) reason(raw string) (string, class) {
	if raw == "" {
		return "", quiet
	}
	if list, ok := strings.CutPrefix(raw, "Could not record hub health in the database. "); ok {
		return l.unrecordedHealth(list), shown
	}
	for _, r := range reasons {
		if m := r.re.FindStringSubmatch(raw); m != nil {
			return r.render(l, m), r.class
		}
	}
	return raw, shown
}

func exact(raw string, c class, en, ru string) reasonRule {
	return reasonRule{regexp.MustCompile("^" + regexp.QuoteMeta(raw) + "$"), c, func(l Locale, _ []string) string {
		return l.t(text{en, ru})
	}}
}

// pattern fills {1}, {2}… with the groups of re.
func pattern(re string, en, ru string) reasonRule {
	return reasonRule{regexp.MustCompile(re), shown, func(l Locale, m []string) string {
		pairs := make([]string, 0, 2*len(m))
		for i, group := range m[1:] {
			pairs = append(pairs, strconv.Itoa(i+1), group)
		}
		return l.t(text{en, ru}, pairs...)
	}}
}

func custom(re string, render func(l Locale, m []string) string) reasonRule {
	return reasonRule{regexp.MustCompile(re), shown, render}
}

var roles = map[string]text{
	"owner": {"owner", "владелец"}, "developer": {"developer", "разработчик"}, "observer": {"observer", "наблюдатель"},
}

func (l Locale) role(name string) string {
	if r, ok := roles[name]; ok {
		return l.t(r)
	}
	return name
}

// isoDate shows a date the features write as YYYY-MM-DD; anything else stays as it came.
func (l Locale) isoDate(s string) string {
	if at, err := time.Parse(time.DateOnly, s); err == nil {
		return l.date(at)
	}
	return s
}

// featureDuration reads a duration the features write as "N s" or "N min".
func (l Locale) featureDuration(s string) string {
	n, unit, _ := strings.Cut(s, " ")
	value, err := strconv.Atoi(n)
	if err != nil {
		return s
	}
	if unit == "min" {
		return l.duration(time.Duration(value) * time.Minute)
	}
	return l.duration(time.Duration(value) * time.Second)
}

var reasons = []reasonRule{
	// Sites: probe errors (internal/hub/sites/probe) and state changes.
	exact("timeout", shown, "Timed out", "Превышено время ожидания"),
	exact("dns: no such host", shown, "Domain not found", "Домен не найден"),
	exact("dns: lookup failed", shown, "DNS lookup failed", "Ошибка DNS"),
	exact("dns: query refused", shown, "The DNS server refused the query", "DNS-сервер отклонил запрос"),
	exact("dns: server not found", shown, "The name of the DNS server does not resolve", "Имя DNS-сервера не найдено"),
	exact("dns: alias not resolved by this server", shown, "The name is an alias this DNS server does not resolve",
		"Имя указывает на другое (CNAME), а этот DNS-сервер его не разрешает"),
	custom(`(?s)^dns: expected no ([A-Z]+) record; got (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"Expected no {type} record, got {got}", "Записи {type} быть не должно, получено: {got}"},
			"type", m[1], "got", l.records(m[2]))
	}),
	custom(`(?s)^dns: expected ([A-Z]+) (.+?); got (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"Expected {type} {want}, got {got}", "Ожидалось {type}: {want}, получено: {got}"},
			"type", m[1], "want", l.records(m[2]), "got", l.records(m[3]))
	}),
	exact("tls: unknown authority", shown, "Certificate from an unknown authority", "Сертификат неизвестного центра"),
	exact("tls: certificate expired or not yet valid", shown, "Certificate expired or not yet valid", "Сертификат истёк или ещё не действует"),
	exact("tls: hostname mismatch", shown, "Certificate does not match the host name", "Сертификат не соответствует имени хоста"),
	exact("tls: handshake failed", shown, "TLS handshake failed", "Ошибка TLS-соединения"),
	exact("tls: no peer certificate", shown, "The server sent no certificate", "Сервер не прислал сертификат"),
	exact("connect: refused", shown, "Connection refused", "Соединение отклонено"),
	exact("connect: reset", shown, "Connection reset", "Соединение сброшено"),
	exact("connect: unreachable", shown, "Host unreachable", "Хост недоступен"),
	exact("connect: failed", shown, "Connection failed", "Не удалось подключиться"),
	exact("ping: no reply", shown, "No reply to ping", "Нет ответа на ping"),
	exact("ping: failed", shown, "Ping failed", "Ошибка ping"),
	exact("ping: not available on this hub", shown, "Ping is not available on this hub", "Ping недоступен на этом хабе"),
	exact("ping: IPv6 not available on this hub", shown, "Ping over IPv6 is not available on this hub", "Ping по IPv6 недоступен на этом хабе"),
	exact("http: request failed", shown, "Request failed", "Запрос не удался"),
	exact("http: response headers too large", shown, "The response headers are too large (over 64 KB)", "Слишком большие заголовки ответа (больше 64 КБ)"),
	exact("http: body read failed", shown, "Could not read the response", "Не удалось прочитать ответ"),
	exact("redirect: too many", shown, "Too many redirects", "Слишком много перенаправлений"),
	exact("redirect: body not resent", shown, "A redirect needs the request body sent again", "Перенаправление требует снова отправить тело запроса"),
	exact("egress: address not allowed", shown, "The address is not allowed for this workspace", "Адрес запрещён для этого пространства"),
	exact("egress: hub addresses unknown", shown, "The hub could not find out its own addresses", "Хаб не смог определить свои адреса"),
	exact("http: response is not JSON", shown, "The response is not JSON", "Ответ не в формате JSON"),
	exact("http: response over 1 MiB", shown, "The response is larger than 1 MB, conditions check only smaller ones",
		"Ответ больше 1 МБ, условия проверяют только меньшие"),
	custom(`^condition (\d+) not met: (?:(json|header) (.+)|body) (\w+)$`, func(l Locale, m []string) string {
		return l.t(text{"Condition {n} is not met: expected that {what}", "Условие {n} не выполнено: ожидалось, что {what}"}, "n", m[1], "what", l.condition(m[2], m[3], m[4]))
	}),
	exact("keyword missing", shown, "The expected text is missing from the page", "На странице нет ожидаемого текста"),
	exact("keyword present", shown, "The page contains the unwanted text", "На странице есть нежелательный текст"),
	exact("hub offline", shown, "The hub is offline", "Хаб без сети"),
	pattern(`^status (\d{3})$`, "HTTP {1}", "HTTP {1}"),
	pattern(`^latency (\d+) ms over (\d+) ms$`, "Response time {1} ms, limit {2} ms", "Время ответа {1} мс при пороге {2} мс"),
	exact("recovered", quiet, "Recovered", "Восстановлено"),
	exact("latency normal", quiet, "Response time normal", "Время ответа в норме"),
	exact("deleted", closing, "Deleted", "Удалено"),
	exact("paused", closing, "Checks paused", "Проверки приостановлены"),
	exact("disabled", closing, "Checks turned off", "Проверки выключены"),

	// Certificates (internal/hub/sites/ssl.go).
	custom(`^expires in (-?\d+) days \((\d{4}-\d{2}-\d{2})\)$`, func(l Locale, m []string) string {
		n, _ := strconv.Atoi(m[1])
		return l.t(text{"Expires in {n} {days} ({date})", "Истекает через {n} {days} ({date})"}, "n", m[1],
			"days", l.plural(n, [2]string{"day", "days"}, [3]string{"день", "дня", "дней"}), "date", l.isoDate(m[2]))
	}),
	exact("expired", shown, "Expired", "Истёк"),
	exact("not yet valid", shown, "Not valid yet", "Ещё не действует"),
	exact("untrusted chain", shown, "Untrusted certificate chain", "Недоверенная цепочка сертификатов"),
	exact("hostname mismatch", shown, "Does not match the host name", "Не соответствует имени хоста"),
	exact("certificate replaced", shown, "Certificate replaced", "Сертификат заменён"),
	exact("linked", closing, "Linked to a site", "Привязан к сайту"),
	exact("connected", quiet, "Connected", "Подключение есть"),
	exact("certificate verified", quiet, "Certificate verified", "Сертификат проверен"),
	exact("expiry threshold cleared", closing, "Further from expiry than the warning threshold", "До истечения больше, чем порог предупреждения"),

	// Domains (internal/hub/sites/domains.go).
	custom(`^(\S+) expires in (-?\d+) days \((\d{4}-\d{2}-\d{2})\)$`, func(l Locale, m []string) string {
		n, _ := strconv.Atoi(m[2])
		return l.t(text{"{domain} expires in {n} {days} ({date})", "{domain} истекает через {n} {days} ({date})"},
			"domain", m[1], "n", m[2], "days", l.plural(n, [2]string{"day", "days"}, [3]string{"день", "дня", "дней"}),
			"date", l.isoDate(m[3]))
	}),
	custom(`^(\S+) expired on (\d{4}-\d{2}-\d{2})$`, func(l Locale, m []string) string {
		return l.t(text{"{domain} expired on {date}", "Регистрация {domain} истекла {date}"}, "domain", m[1], "date", l.isoDate(m[2]))
	}),
	exact("domain check off", closing, "Domain check turned off", "Проверка домена выключена"),

	// Servers and containers (internal/hub/hostmetrics).
	custom(`^no data for (\d+) s$`, func(l Locale, m []string) string {
		return l.t(text{"No data for {d}", "Нет данных {d}"}, "d", l.featureDuration(m[1]+" s"))
	}),
	custom(`^(CPU|memory|swap) ([\d.]+)% for (\d+ (?:s|min)) \(threshold ([\d.]+)%\)$`, func(l Locale, m []string) string {
		label := map[string]text{"CPU": {"CPU", "CPU"}, "memory": {"Memory", "Память"}, "swap": {"Swap", "Swap"}}[m[1]]
		return l.t(text{"{label} {v}% for {d} (limit {t}%)", "{label} {v}% в течение {d} (порог {t}%)"},
			"label", l.t(label), "v", l.number(m[2]), "d", l.featureDuration(m[3]), "t", l.number(m[4]))
	}),
	custom(`^load ([\d.]+) for (\d+ (?:s|min)) \(threshold ([\d.]+) = ([\d.]+) × (\d+) cores\)$`, func(l Locale, m []string) string {
		n, _ := strconv.Atoi(m[5])
		return l.t(text{"Load {v} for {d} (limit {t} = {r} × {n} {cores})", "Нагрузка {v} в течение {d} (порог {t} = {r} × {n} {cores})"},
			"v", l.number(m[1]), "d", l.featureDuration(m[2]), "t", l.number(m[3]), "r", l.number(m[4]), "n", m[5],
			"cores", l.plural(n, [2]string{"core", "cores"}, [3]string{"ядро", "ядра", "ядер"}))
	}),
	custom(`^(.+) at ([\d.]+)% \(threshold ([\d.]+)%\)$`, func(l Locale, m []string) string {
		return l.t(text{"{mount} at {v}% (limit {t}%)", "{mount} заполнен на {v}% (порог {t}%)"},
			"mount", m[1], "v", l.number(m[2]), "t", l.number(m[3]))
	}),
	custom(`^(.+) at ([\d.]+) °C for (\d+ (?:s|min)) \(threshold ([\d.]+) °C\)$`, func(l Locale, m []string) string {
		return l.t(text{"{sensor} at {v} °C for {d} (limit {t} °C)", "{sensor}: {v} °C в течение {d} (порог {t} °C)"},
			"sensor", m[1], "v", l.number(m[2]), "d", l.featureDuration(m[3]), "t", l.number(m[4]))
	}),
	exact("back online", quiet, "Back online", "Снова на связи"),
	exact("back to normal", quiet, "Back to normal", "Снова в норме"),
	exact("running", quiet, "Running", "Работает"),
	exact("token rotated", closing, "Agent token replaced", "Токен агента заменён"),
	exact("server deleted", closing, "Server deleted", "Сервер удалён"),
	exact("docker monitoring off", closing, "Docker monitoring turned off", "Мониторинг Docker выключен"),
	exact("rule disabled", closing, "Alert rule turned off", "Правило оповещения выключено"),
	exact("docker unavailable", shown, "Docker is unavailable", "Docker недоступен"),
	exact("removed", closing, "Container removed", "Контейнер удалён"),
	exact("mount gone", closing, "Disk no longer mounted", "Диск больше не смонтирован"),
	exact("disk data gone", closing, "The server no longer reports its disks", "Сервер больше не передаёт данные о дисках"),
	exact("sensor gone", closing, "Sensor no longer reported", "Датчик больше не передаётся"),
	exact("exited", shown, "Exited", "Завершён"),
	exact("dead", shown, "Dead", "Не работает (dead)"),
	exact("restarting", shown, "Keeps restarting", "Перезапускается"),
	exact("created", shown, "Created, not started", "Создан, но не запущен"),
	exact("removing", shown, "Being removed", "Удаляется"),

	// Backups (internal/hub/backups).
	pattern(`^backup due at (.+) did not complete$`, "The backup due at {1} did not complete", "Бэкап, запланированный на {1}, не выполнен"),
	exact("storage refused by hub: hub disk space low", shown,
		"The hub refused the storage: its disk is almost full", "Хаб отказал в хранилище: на его диске мало места"),
	exact("storage refused by hub: workspace storage limit reached", shown,
		"The hub refused the storage: the workspace storage limit is reached", "Хаб отказал в хранилище: достигнут лимит хранилища пространства"),
	exact("no space is left on the SFTP server", shown,
		"No space is left on the SFTP server", "На SFTP-сервере закончилось место"),
	exact("the SFTP server shows another host key: accept it in the storage settings", shown,
		"The SFTP server shows another host key: accept it in the storage settings",
		"У SFTP-сервера другой ключ хоста: примите его в настройках хранилища"),
	exact("the SFTP server refused access", shown, "The SFTP server refused access", "SFTP-сервер отказал в доступе"),
	exact("the SFTP server could not be reached", shown, "The SFTP server could not be reached", "Нет связи с SFTP-сервером"),
	exact("the network rules of the workspace do not allow the address of the SFTP server", shown,
		"The network rules of the workspace do not allow the address of the SFTP server",
		"Сетевые правила пространства запрещают адрес SFTP-сервера"),
	exact("the repository is not on the SFTP server: check that its disk is mounted", shown,
		"The repository is not on the SFTP server: check that its disk is mounted",
		"На SFTP-сервере нет репозитория: проверьте, подключён ли его диск"),
	exact("the storage answers without the repository", shown,
		"The storage answers, but the repository is not in it: check that the server's disk is mounted and that nothing emptied the folder or the bucket",
		"Хранилище отвечает, но репозитория в нём нет: проверьте, подключён ли диск сервера и не опустела ли папка или бакет"),
	exact("versioning is off on the hub backup bucket", shown,
		"Deletes are refused until versioning is on again, because they would be final. Backups go on",
		"Удаления отклоняются, пока версионирование не включат: они были бы безвозвратными. Бэкапы продолжаются"),
	exact("the hub backup bucket has versioning, or holds no repository", quiet,
		"Deletes work again", "Удаления снова работают"),
	exact("the repository is in its storage", quiet, "The repository is in its storage", "Репозиторий на месте"),
	exact("the snapshot is not in the hub's storage", shown,
		"The agent reported a backup, but its snapshot is not in the hub's storage",
		"Агент сообщил о бэкапе, но его снимка нет в хранилище хаба"),
	pattern(`^Backups younger than the minimum retention age are missing from the storage: (\d+)$`,
		"Backups younger than the minimum retention age are missing from the storage: {1}",
		"Из хранилища пропали бэкапы моложе минимального срока хранения: {1}"),
	exact("backup succeeded", quiet, "Backup succeeded", "Бэкап выполнен"),
	exact("source removed", closing, "Backup source removed", "Источник бэкапа удалён"),
	exact("the agent no longer reports it", shown,
		"The agent no longer lists this source. If you removed it on purpose, turn the backup job off",
		"Агент больше не показывает этот источник. Если вы убрали его намеренно, выключите задание бэкапа"),
	pattern(`^(\d+) files on the hub's disk were damaged before the move to the hub bucket, the first is (\S+)$`,
		"Files damaged on the hub's disk before the move to its bucket: {1}, the first is {2}. Older dumps may not restore: check the repository and make a new backup",
		"До переезда в бакет хаба на его диске были повреждены файлы: {1}, первый: {2}. Старые дампы могут не восстановиться: проверьте репозиторий и сделайте новый бэкап"),
	exact("message delivered", quiet, "Message delivered", "Сообщение доставлено"),
	exact("channel deleted", closing, "Channel deleted", "Канал удалён"),
	exact("channel turned off", closing, "Channel turned off", "Канал выключен"),
	exact("channel settings changed", closing, "Channel settings changed", "Настройки канала изменены"),
	exact("more than 200 incidents of one kind within an hour", shown,
		"More than 200 incidents of one kind within an hour. New ones are not recorded until there are fewer",
		"Больше 200 инцидентов одного вида за час. Новые не записываются, пока их не станет меньше"),
	exact("no room on the disk", shown, "Not enough free disk space for a copy of the database",
		"На диске не хватает места для копии базы"),
	exact("backup job disabled", closing, "Backup job turned off", "Задание бэкапа выключено"),
	{regexp.MustCompile(`^Alert closed by hand by (.+)$`), closing, func(l Locale, m []string) string {
		return l.t(text{"Closed by hand ({1})", "Закрыто вручную ({1})"}, "1", m[1])
	}},
	exact("Backup object deletion refused outside a maintenance window", shown,
		"Backup object deletion refused outside a maintenance window", "Удаление объектов бэкапа вне окна обслуживания запрещено"),
	exact("Backup snapshot deletion refused before the minimum retention age", shown,
		"Backup snapshot deletion refused before the minimum retention age", "Удаление снимка раньше минимального срока хранения запрещено"),
	pattern(`^Backup maintenance for (.+) reached the deletion limit$`,
		"Backup maintenance for {1} reached the deletion limit", "Обслуживание бэкапов {1} достигло лимита удаления"),
	pattern(`^(.+) can read the backups of (.+) until (.+), and up to (.+) while the access is in use(.*)$`,
		"{1} can read the backups of {2} until {3}, and up to {4} while the access is in use{5}",
		"{1} может читать бэкапы {2} до {3}, а пока доступом пользуются, до {4}{5}"),
	pattern(`^(.+) can read the backups of (.+) until (.+)$`, "{1} can read the backups of {2} until {3}", "{1} может читать бэкапы {2} до {3}"),
	pattern(`^(.+) issued a new agent token for (.+): the agent that takes it can read its backups$`,
		"{1} issued a new agent token for {2}: the agent that takes it can read its backups",
		"{1}: выпущен новый токен агента для {2}. Агент, который его получит, сможет читать бэкапы этого сервера"),
	pattern(`^(.+) allowed one cleanup of more than half of the backups of (.+)$`,
		"{1} allowed one cleanup of more than half of the backups of {2}", "{1}: разрешена одна очистка более половины бэкапов {2}"),
	pattern(`^retention will decrease on (.+)$`, "Retention will decrease on {1}", "Срок хранения уменьшится {1}"),
	custom(`^Dump of (\d+) bytes is under half the median of the last (\d+) \((\d+) bytes\)$`, func(l Locale, m []string) string {
		size, _ := strconv.ParseInt(m[1], 10, 64)
		median, _ := strconv.ParseInt(m[3], 10, 64)
		return l.t(text{
			"The dump is {size}, under half the median of the last {count} ({median})",
			"Дамп весит {size}: меньше половины медианы последних {count} ({median})",
		},
			"size", l.bytes(size), "count", m[2], "median", l.bytes(median))
	}),
	custom(`^Workspace (.+) proposed to keep new dumps in (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"Workspace {1} proposed to keep new dumps in {2}", "Пространство {1} предлагает хранить новые дампы: {2}"},
			"1", m[1], "2", l.target(m[2]))
	}),
	custom(`^(.+) proposed to keep new dumps in (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"{1} proposed to keep new dumps in {2}", "{1} предлагает хранить новые дампы: {2}"}, "1", m[1], "2", l.target(m[2]))
	}),
	custom(`^(.+) approved keeping new dumps in (.+) from (\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z)$`, func(l Locale, m []string) string {
		from := m[3]
		if at, err := time.Parse(time.RFC3339, m[3]); err == nil {
			from = l.day(at) + " " + l.clock(at)
		}
		return l.t(text{"{1} approved keeping new dumps in {2} from {3}", "{1} одобряет хранение новых дампов ({2}) с {3}"},
			"1", m[1], "2", l.target(m[2]), "3", from)
	}),
	custom(`^(.+) cancelled keeping new dumps in (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"{1} cancelled keeping new dumps in {2}", "{1} отменяет хранение новых дампов ({2})"}, "1", m[1], "2", l.target(m[2]))
	}),
	custom(`^New dumps now go to (.+)\. The old repositories of some servers could not be read; run "sudo watchet-agent backup setup" again on: (.+)$`,
		func(l Locale, m []string) string {
			return l.t(text{
				`New dumps now go to {1}. The old repositories of some servers could not be read; run "sudo watchet-agent backup setup" again on: {2}`,
				"Новые дампы теперь хранятся: {1}. Старые репозитории части серверов прочитать не удалось; снова выполните «sudo watchet-agent backup setup» на серверах: {2}",
			}, "1", l.target(m[1]), "2", m[2])
		}),
	custom(`^(.+) replaced the sign-in of (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"{1} replaced the sign-in of {2}", "{1} меняет вход на сервер ({2})"}, "1", m[1], "2", l.target(m[2]))
	}),
	custom(`^(.+) accepted a new host key of (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"{1} accepted a new host key of {2}", "{1} принимает новый ключ хоста ({2})"}, "1", m[1], "2", l.target(m[2]))
	}),
	custom(`^(SFTP storage ".*") has (\d+) of (\d+) bytes free$`, func(l Locale, m []string) string {
		free, _ := strconv.ParseInt(m[2], 10, 64)
		total, _ := strconv.ParseInt(m[3], 10, 64)
		return l.t(text{"{1}: {free} free of {total}", "{1}: свободно {free} из {total}"},
			"1", l.target(m[1]), "free", l.bytes(free), "total", l.bytes(total))
	}),
	custom(`^(.+) replaced the access key of (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"{1} replaced the access key of {2}", "{1} заменяет ключ доступа ({2})"}, "1", m[1], "2", l.target(m[2]))
	}),
	custom(`^The change to (.+) could not be applied: (.+)$`, func(l Locale, m []string) string {
		cause := m[2]
		if ru, ok := applyErrors[cause]; ok {
			cause = l.t(text{cause, ru})
		}
		return l.t(text{"The change to {1} could not be applied: {2}. The hub tries again every minute", "Не удалось перейти на новое хранилище ({1}): {2}. Хаб повторяет попытку каждую минуту"},
			"1", l.target(m[1]), "2", cause)
	}),
	custom(`^New dumps now go to (.+)$`, func(l Locale, m []string) string {
		return l.t(text{"New dumps now go to {1}", "Новые дампы теперь хранятся: {1}"}, "1", l.target(m[1]))
	}),
	exact("storage target changed", closing, "Backup storage changed", "Хранилище бэкапов сменилось"),
	custom(`^Backup storage has (\d+) bytes free; reserve is (\d+) bytes$`, func(l Locale, m []string) string {
		free, _ := strconv.ParseInt(m[1], 10, 64)
		reserve, _ := strconv.ParseInt(m[2], 10, 64)
		return l.t(text{"{free} free for backups, the reserve is {reserve}", "Свободно {free} для бэкапов, резерв {reserve}"},
			"free", l.bytes(free), "reserve", l.bytes(reserve))
	}),
	pattern(`^Backup storage has (\d+) inodes free; reserve is (\d+) inodes$`,
		"{1} inodes free for backups, the reserve is {2}", "Свободно инодов для бэкапов: {1}, резерв {2}"),

	// Heartbeats (internal/hub/heartbeats).
	custom(`^missed: no ping by (\d{4}-\d{2}-\d{2} \d{2}:\d{2}) UTC$`, func(l Locale, m []string) string {
		by := m[1]
		if at, err := time.Parse("2006-01-02 15:04", m[1]); err == nil {
			by = l.day(at) + " " + l.clock(at)
		}
		return l.t(text{"No ping by {by}", "Нет пинга к {by}"}, "by", by)
	}),
	exact("run did not finish", shown, "A run started and did not finish within the grace", "Запуск не завершился за запас времени"),
	exact("failure reported", shown, "The job reported a failure", "Задача сообщила об ошибке"),
	pattern(`(?s)^failure reported: (.+)$`, "The job reported a failure: {1}", "Задача сообщила об ошибке: {1}"),
	exact("ping received", quiet, "Ping received", "Пинг получен"),

	// Errors (internal/hub/errtrack).
	pattern(`^(\d+) new or returning errors during maintenance$`, "{1} new or returning errors during maintenance",
		"Новых и вернувшихся ошибок за время обслуживания: {1}"),
	pattern(`^(\d+) new or returning errors during maintenance; The project reached its limit of (\d+) issues; new kinds of errors are not reported until .+$`,
		"{1} new or returning errors during maintenance. The project reached its limit of {2} issues. New kinds of errors are not reported until you resolve, ignore or delete some issues",
		"Новых и вернувшихся ошибок за время обслуживания: {1}. В проекте достигнут предел ошибок: {2}. О новых видах ошибок уведомлений не будет, пока часть старых не отмечена решёнными, не игнорируется или не удалена"),
	pattern(`^The project reached its limit of (\d+) issues; new kinds of errors are not reported until .+$`,
		"The project reached its limit of {1} issues. New kinds of errors are not reported until you resolve, ignore or delete some issues",
		"В проекте достигнут предел ошибок: {1}. О новых видах ошибок уведомлений не будет, пока часть старых не отмечена решёнными, не игнорируется или не удалена"),
	exact("More than 20 new or regressed issues in 10 minutes; the rest are not notified until the window ends", shown,
		"More than 20 new or returning errors in 10 minutes; the rest are not sent until the window ends",
		"Больше 20 новых или вернувшихся ошибок за 10 минут; остальные не присылаются до конца окна"),
	pattern(`(?s)^(\d+) events in the last hour, about (\d+) an hour before(.*)$`,
		"{1} events in the last hour, about {2} an hour before{3}",
		"Событий за последний час: {1}, до этого в среднем {2} в час{3}"),
	exact("issue closed", closing, "The error was resolved, ignored or deleted", "Ошибка решена, игнорируется или удалена"),

	// Workspace notices (internal/hub/alerting/admin.go).
	custom(`^Hub admin (.+) joined as (\w+)$`, func(l Locale, m []string) string {
		return l.t(text{"Hub admin {name} joined as {role}", "Администратор хаба {name} добавлен в пространство: {role}"},
			"name", m[1], "role", l.role(m[2]))
	}),
	custom(`^Hub admin (.+) changed their role from (\w+) to (\w+)$`, func(l Locale, m []string) string {
		return l.t(text{"Hub admin {name} changed their role from {from} to {to}", "Администратор хаба {name} сменил себе роль: {from} → {to}"},
			"name", m[1], "from", l.role(m[2]), "to", l.role(m[3]))
	}),
	pattern(`^Hub admin (.+) made (.+) the owner$`, "Hub admin {1} made {2} the owner", "Администратор хаба {1}: новый владелец {2}"),
	pattern(`^Hub admin (.+) invited (.+) to become the owner$`, "Hub admin {1} invited {2} to become the owner",
		"Администратор хаба {1} пригласил стать владельцем: {2}"),
	pattern(`^(.+) accepted the ownership invitation from hub admin (.+) and is now the owner$`,
		"{1} accepted the ownership invitation from hub admin {2} and is now the owner",
		"Новый владелец {1}: принято приглашение администратора хаба {2}"),
	pattern(`^Hub admin (.+) disabled the account of the owner (.+)$`, "Hub admin {1} disabled the account of the owner {2}",
		"Администратор хаба {1}: учётная запись владельца {2} отключена"),
	pattern(`^The account of the owner (.+) was disabled from the command line$`,
		"The account of the owner {1} was disabled from the command line", "Учётная запись владельца {1} отключена из командной строки"),

	// Hub health (internal/hub/alerting/jobs.go).
	exact("component healthy", quiet, "The component works", "Компонент работает"),
	exact("All components healthy", quiet, "All components healthy", "Все компоненты в порядке"),
	pattern(`^free (\d+) MB < (\d+) MB$`, "{1} MB free, the hub needs {2} MB", "Свободно {1} МБ, хабу нужно {2} МБ"),
	exact("the check does not answer", shown, "The check does not answer", "Проверка не отвечает"),
	exact("not healthy", shown, "The component does not work", "Компонент не работает"),
	exact("network offline", shown, "No connection to the internet", "Нет подключения к интернету"),
	exact("no recent scheduled site checks", shown, "No scheduled site checks lately", "Давно не было плановых проверок сайтов"),
	exact("metrics minute rollup is more than 10 minutes behind", shown,
		"Server metrics are processed more than 10 minutes late", "Метрики серверов обрабатываются с опозданием больше 10 минут"),
	exact("no successful hourly maintenance run in the past two hours", shown,
		"The hourly cleanup has not succeeded for two hours", "Ежечасная очистка не выполняется уже два часа"),
	exact("the public or machine URL of the hub does not resolve, so checks and messages are refused", shown,
		"The public or machine URL of the hub does not resolve, so checks and messages are refused",
		"Публичный или машинный URL хаба не разрешается в DNS, поэтому проверки и сообщения не выполняются"),
	exact("the database does not take writes", shown, "The database does not take writes", "База данных не принимает записи"),
	exact("a run of the job does not end", shown, "A run of the job does not end", "Запуск задачи не завершается"),
	pattern(`^every run of the job fails: (.*)$`, "Every run fails: {1}", "Каждый запуск завершается ошибкой: {1}"),
}

// conditionTexts word what a condition of an HTTP check asks for, without the value (S23-ERR-1).
var conditionTexts = map[string]text{
	"equals":       {"{what} equals the set value", "{what} совпадает с заданным значением"},
	"not_equals":   {"{what} does not equal the set value", "{what} не совпадает с заданным значением"},
	"contains":     {"{what} contains the set text", "{what} содержит заданный текст"},
	"not_contains": {"{what} does not contain the set text", "{what} не содержит заданный текст"},
	"exists":       {"{what} exists", "{what} есть в ответе"},
	"not_exists":   {"{what} does not exist", "{what} отсутствует в ответе"},
	"greater":      {"{what} is greater than the set value", "{what} больше заданного значения"},
	"less":         {"{what} is less than the set value", "{what} меньше заданного значения"},
}

func (l Locale) condition(source, name, op string) string {
	what := l.t(text{"the body", "тело ответа"})
	switch source {
	case "json":
		what = l.t(text{"the JSON field {1}", "поле JSON {1}"}, "1", name)
	case "header":
		what = l.t(text{"the header {1}", "заголовок {1}"}, "1", name)
	}
	if words, ok := conditionTexts[op]; ok {
		return l.t(words, "what", what)
	}
	return what
}

// applyErrors are the Russian texts of a failed storage change's causes (applyErrorTexts in internal/hub/backups).
var applyErrors = map[string]string{
	"the current storage refused access":                                                 "текущее хранилище отказало в доступе",
	"the bucket or the repository is missing in the current storage":                     "в текущем хранилище нет бакета или репозитория",
	"the current storage could not be reached":                                           "нет связи с текущим хранилищем",
	"the network rules of the workspace do not allow the address of the current storage": "сетевые правила пространства запрещают адрес текущего хранилища",
	"the current storage failed":                                                         "ошибка текущего хранилища",
	"the new storage refused access":                                                     "новое хранилище отказало в доступе",
	"the bucket or the repository is missing in the new storage":                         "в новом хранилище нет бакета или репозитория",
	"the new storage could not be reached":                                               "нет связи с новым хранилищем",
	"the network rules of the workspace do not allow the address of the new storage":     "сетевые правила пространства запрещают адрес нового хранилища",
	"the new storage failed":                                                             "ошибка нового хранилища",
	"the current storage shows another host key than the accepted one":                   "ключ хоста текущего хранилища не совпадает с принятым",
	"no space is left in the current storage":                                            "в текущем хранилище нет места",
	"the new storage shows another host key than the accepted one":                       "ключ хоста нового хранилища не совпадает с принятым",
	"no space is left in the new storage":                                                "в новом хранилище нет места",
	"the hub failed, see its log":                                                        "ошибка на хабе, подробности в его журнале",
}

var moreRecords = regexp.MustCompile(` \+(\d+) more$`)

// records translates the words of a list of DNS records (S22-CMP-2); the records themselves stay as they are.
func (l Locale) records(list string) string {
	if list == "no record" {
		return l.t(text{"no record", "записи нет"})
	}
	more := moreRecords.FindStringSubmatch(list)
	parts := strings.Split(moreRecords.ReplaceAllString(list, ""), ", ")
	for i, part := range parts {
		if part == "private address" {
			parts[i] = l.t(text{"a private address", "приватный адрес"})
		}
	}
	list = strings.Join(parts, ", ")
	if more != nil {
		list += l.t(text{" and {n} more", " и ещё {n}"}, "n", more[1])
	}
	return list
}

var (
	ownBucket    = regexp.MustCompile(`^bucket "(.*)"(?: \((.+) at (.+)\))?$`)
	bucketTarget = regexp.MustCompile(`^bucket (.+) at (.+)$`) // in incidents of earlier versions
	serverTarget = regexp.MustCompile(`^SFTP storage "(.*)"(?: \((.+), path (.+)\))?$`)
)

// unrecordedHealth words the components of the message sent past the database, one a line (S1-ENG-18).
func (l Locale) unrecordedHealth(list string) string {
	lines := []string{l.t(text{"Could not record hub health in the database.", "Не удалось записать состояние хаба в базу данных."})}
	for part := range strings.SplitSeq(list, "; ") {
		if part != "" {
			lines = append(lines, l.component(part))
		}
	}
	return strings.Join(lines, "\n")
}

// component words "<component>: <detail>" of the message sent past the database (S1-ENG-18).
func (l Locale) component(raw string) string {
	name, detail, found := strings.Cut(raw, ": ")
	if !found {
		return raw
	}
	if known, ok := l.componentName(name); ok {
		name = known
		detail, _ = l.reason(detail)
	}
	first, size := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(first)) + name[size:] + ": " + detail
}

// target names a backup storage target of a reason: "hub storage", `bucket "<name>"` or `SFTP storage "<name>"`, for hub
// admins with the place of the bucket or the server's address and path.
func (l Locale) target(raw string) string {
	if raw == "hub storage" {
		return l.t(text{"hub storage", "хранилище хаба"})
	}
	if m := ownBucket.FindStringSubmatch(raw); m != nil {
		name := l.t(text{"bucket \"{name}\"", "бакет «{name}»"}, "name", m[1])
		if m[2] == "" {
			return name
		}
		return name + l.t(text{" ({bucket} at {endpoint})", " ({bucket} на {endpoint})"}, "bucket", m[2], "endpoint", m[3])
	}
	if m := bucketTarget.FindStringSubmatch(raw); m != nil {
		return l.t(text{"bucket {bucket} at {endpoint}", "бакет {bucket} на {endpoint}"}, "bucket", m[1], "endpoint", m[2])
	}
	if m := serverTarget.FindStringSubmatch(raw); m != nil {
		name := l.t(text{"SFTP storage \"{name}\"", "SFTP-хранилище «{name}»"}, "name", m[1])
		if m[2] == "" {
			return name
		}
		return name + l.t(text{" ({address}, path {path})", " ({address}, путь {path})"}, "address", m[2], "path", m[3])
	}
	return raw
}
