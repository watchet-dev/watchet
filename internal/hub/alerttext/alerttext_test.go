package alerttext_test

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerttext"
)

var update = flag.Bool("update", false, "rewrite testdata/messages.txt")

var (
	opened  = time.Date(2026, 12, 16, 11, 5, 0, 0, time.UTC)
	resolve = opened.Add(7 * time.Minute)
)

// samples cover every event type; the golden file doubles as the examples of the pull request.
var samples = []struct {
	name  string
	alert alerttext.Alert
}{
	{"site opened", alerttext.Alert{Event: "opened", Kind: "site_down", Name: "example.com", Workspace: "Client A", Severity: "critical", Reason: "status 502", Started: opened, At: opened}},
	{"site reminder", alerttext.Alert{Event: "reminder", Kind: "site_down", Name: "example.com", Workspace: "Client A", Severity: "critical", Reason: "timeout", Started: opened, At: opened.Add(2*time.Hour + 10*time.Minute)}},
	{"site resolved", alerttext.Alert{Event: "resolved", Kind: "site_down", Name: "example.com", Workspace: "Client A", Severity: "critical", Reason: "recovered", Started: opened, At: resolve}},
	{"site deleted", alerttext.Alert{Event: "resolved", Kind: "site_down", Name: "example.com", Workspace: "Client A", Severity: "critical", Reason: "deleted", Started: opened, At: resolve}},
	{"ssl escalated", alerttext.Alert{Event: "escalated", Kind: "ssl_expiry", Name: "example.com:443", Workspace: "Client A", Severity: "critical", Reason: "expires in 3 days (2026-12-19)", Started: opened.Add(-26 * time.Hour), At: opened}},
	{"domain opened", alerttext.Alert{Event: "opened", Kind: "domain_expiry", Name: "www.example.com:443", Workspace: "Client A", Severity: "warning", Reason: "example.com expires in 21 days (2027-01-06)", Started: opened, At: opened}},
	{"domain check off", alerttext.Alert{Event: "resolved", Kind: "domain_expiry", Name: "www.example.com:443", Workspace: "Client A", Severity: "warning", Reason: "domain check off", Started: opened, At: resolve}},
	{"cpu opened", alerttext.Alert{Event: "opened", Kind: "cpu", Name: "web-1", Workspace: "Client A", Severity: "warning", Reason: "CPU 95.5% for 5 min (threshold 90%)", Started: opened, At: opened}},
	{"container resolved", alerttext.Alert{Event: "resolved", Kind: "container_down", Name: "web-1", Detail: "nginx", Workspace: "Client A", Severity: "warning", Reason: "running", Started: opened, At: resolve}},
	{"error point", alerttext.Alert{Event: "point", Kind: "error_new_issue", Name: "shop", Workspace: "Client A", Severity: "warning", Reason: "TypeError at app.js · production", Started: opened, At: opened}},
	{"hub opened", alerttext.Alert{Event: "opened", Kind: "hub_health", Name: "Hub health", Severity: "critical", Reason: "network: offline for 2 min", Started: opened, At: opened}},
	{"unknown kind", alerttext.Alert{Event: "resolved", Kind: "test_down", Name: "fixture", Workspace: "W", Severity: "info", Reason: "fixture", Started: opened, At: resolve.Add(24 * time.Hour)}},
}

func render() string {
	var out strings.Builder
	for _, lang := range []string{"en", "ru"} {
		l := alerttext.New(lang, "Europe/Moscow")
		for _, s := range samples {
			title, body := l.Message(s.alert)
			out.WriteString("== " + lang + " " + s.name + "\n" + title + "\n" + body + "\n" + l.OpenLabel() + "\n")
		}
		title, body := l.Test("Client A", opened)
		out.WriteString("== " + lang + " test\n" + title + "\n" + body + "\n")
		out.WriteString("== " + lang + " summary\n" + l.SummaryTitle() + "\n" + l.SummaryPrefix(3) + "a, b, c\n")
	}
	return out.String()
}

func TestS9_MSG_2_S9_MSG_4_S9_MSG_5_Golden(t *testing.T) {
	t.Parallel()
	got := render()
	if *update {
		if err := os.WriteFile("testdata/messages.txt", []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/messages.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("messages differ from testdata/messages.txt (go test -run Golden -update):\n%s", got)
	}
	for _, line := range []string{
		"example.com не отвечает\nПространство: Client A\nПричина: HTTP 502\nС 14:05\n",
		"example.com снова работает\nПространство: Client A\nНе работал 14:05–14:12 (7 мин)\nОткрыть в Watchet",
		"example.com is down\nWorkspace: Client A\nReason: HTTP 502\nSince 14:05\nOpen in Watchet",
		"Still open\nReason: Timed out\nSince 14:05 (2 h 10 min)",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q", line)
		}
	}
}

func TestS9_MSG_2_Spans(t *testing.T) {
	t.Parallel()
	l := alerttext.New("en", "UTC")
	start := time.Date(2026, 12, 15, 23, 50, 0, 0, time.UTC)
	_, body := l.Message(alerttext.Alert{Event: "resolved", Kind: "site_down", Name: "a", Started: start, At: start.Add(20 * time.Minute)})
	if body != "Was down 15 Dec 23:50 – 16 Dec 00:10 (20 min)" {
		t.Fatalf("cross-day span = %q", body)
	}
	_, body = l.Message(alerttext.Alert{Event: "reminder", Kind: "site_down", Name: "a", Started: start, At: start.Add(3*24*time.Hour + 4*time.Hour)})
	if !strings.HasSuffix(body, "Since 15 Dec 23:50 (3 d 4 h)") {
		t.Fatalf("since = %q", body)
	}
	if got := alerttext.New("xx", "Mars/Base").Lang(); got != "en" {
		t.Fatalf("fallback language = %q", got)
	}
}

func TestS1_ENG_17_ComponentOfTheHub(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, event, detail, reason, title, body string }{
		{"en", "opened", "disk", "free 97 MB < 512 MB", "The hub has a problem: disk space", "Reason: 97 MB free, the hub needs 512 MB\nSince 11:05"},
		{"ru", "opened", "disk", "free 97 MB < 512 MB", "Проблема в работе хаба: место на диске", "Причина: Свободно 97 МБ, хабу нужно 512 МБ\nС 11:05"},
		{"en", "resolved", "db_integrity", "component healthy", "The hub's problem is over: database integrity", "Lasted 11:05–11:12 (7 min)"},
		{"en", "opened", "job:backups_lock", "every run of the job fails: access denied", "The hub has a problem: background job backups_lock", "Reason: Every run fails: access denied\nSince 11:05"},
		{"ru", "opened", "job:backups_lock", "a run of the job does not end", "Проблема в работе хаба: фоновая задача backups_lock", "Причина: Запуск задачи не завершается\nС 11:05"},
		{"ru", "resolved", "newer_one", "component healthy", "Проблема в работе хаба устранена: newer_one", "Длилось 11:05–11:12 (7 мин)"},
	} {
		at := opened
		if tc.event == "resolved" {
			at = resolve
		}
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{
			Event: tc.event, Kind: "hub_health", Name: "Hub health", Detail: tc.detail, Severity: "critical", Reason: tc.reason, Started: opened, At: at,
		})
		if title != tc.title || body != tc.body {
			t.Errorf("%s %s: %q %q", tc.lang, tc.detail, title, body)
		}
	}
}

// TestS1_ENG_18_DirectReason: the message sent past the database names the components in the channel's language.
func TestS1_ENG_18_DirectReason(t *testing.T) {
	t.Parallel()
	raw := "Could not record hub health in the database. database: the database does not take writes; disk: free 97 MB < 512 MB; newer: some: text"
	for lang, want := range map[string]string{
		"en": "Reason: Could not record hub health in the database.\n" +
			"Database writes: The database does not take writes\nDisk space: 97 MB free, the hub needs 512 MB\nNewer: some: text\nSince 11:05",
		"ru": "Причина: Не удалось записать состояние хаба в базу данных.\n" +
			"Запись в базу данных: База данных не принимает записи\nМесто на диске: Свободно 97 МБ, хабу нужно 512 МБ\nNewer: some: text\nС 11:05",
	} {
		_, body := alerttext.New(lang, "UTC").Message(alerttext.Alert{
			Event: "opened", Kind: "hub_health", Name: "Hub health", Severity: "critical", Reason: raw, Started: opened, At: opened,
		})
		if body != want {
			t.Errorf("%s: %q, want %q", lang, body, want)
		}
	}
}

func TestS9_MSG_3_Reasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, raw, want string }{
		{"en", "status 404", "HTTP 404"},
		{"ru", "latency 1200 ms over 1000 ms", "Время ответа 1200 мс при пороге 1000 мс"},
		{"ru", "expires in 1 days (2026-12-19)", "Истекает через 1 день (19 дек 2026)"},
		{"ru", "expires in 5 days (2026-12-19)", "Истекает через 5 дней (19 дек 2026)"},
		{"en", "expires in 1 days (2026-12-19)", "Expires in 1 day (19 Dec 2026)"},
		{"ru", "memory 91.5% for 30 s (threshold 90%)", "Память 91,5% в течение 30 с (порог 90%)"},
		{"ru", "load 3.2 for 5 min (threshold 2.0 = 2.0 × 1 cores)", "Нагрузка 3,2 в течение 5 мин (порог 2,0 = 2,0 × 1 ядро)"},
		{"en", "/var at 93.0% (threshold 90%)", "/var at 93.0% (limit 90%)"},
		{"ru", "no data for 180 s", "Нет данных 3 мин"},
		{"ru", "Hub admin Ann joined as developer", "Администратор хаба Ann добавлен в пространство: разработчик"},
		{"ru", "Backup storage has 1610612736 bytes free; reserve is 1073741824 bytes", "Свободно 1,5 ГБ для бэкапов, резерв 1,0 ГБ"},
		{"en", "Backup storage has 99 inodes free; reserve is 100 inodes", "99 inodes free for backups, the reserve is 100"},
		{"ru", "Backup storage has 99 inodes free; reserve is 100 inodes", "Свободно инодов для бэкапов: 99, резерв 100"},
		{"en", "restic: repository is locked", "restic: repository is locked"},
	} {
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{Event: "point", Kind: "test", Name: "n", Reason: tc.raw, Started: opened, At: opened})
		if title != "n: test" || body != tc.want {
			t.Errorf("%s %q: %q %q, want %q", tc.lang, tc.raw, title, body, tc.want)
		}
	}
	_, body := alerttext.New("en", "UTC").Message(alerttext.Alert{Event: "resolved", Kind: "server_offline", Name: "s", Reason: "back online", Started: opened, At: resolve})
	if body != "Was down 11:05–11:12 (7 min)" {
		t.Fatalf("a recovery reason that repeats the title stays: %q", body)
	}
	title, body := alerttext.New("ru", "UTC").Message(alerttext.Alert{Event: "resolved", Kind: "backup_check_failed", Name: "r", Reason: "Alert closed by hand by Ann", Started: opened, At: resolve})
	if title != "r: оповещение закрыто" || !strings.HasPrefix(body, "Закрыто вручную (Ann)\n") {
		t.Fatalf("a manual close: %q %q", title, body)
	}
}

// TestS9_MSG_2_GoneObjectIsNoRecovery: an object that disappeared did not recover, so the title says the alert
// closed and names the object.
func TestS9_MSG_2_GoneObjectIsNoRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, kind, detail, raw, title, body string }{
		{"en", "container_down", "api", "removed", "api on web-1: alert closed", "Container removed\nWas open 11:05–11:12 (7 min)"},
		{"ru", "container_down", "api", "removed", "api на web-1: оповещение закрыто", "Контейнер удалён\nБыло открыто 11:05–11:12 (7 мин)"},
		{"en", "disk", "/data", "mount gone", "/data on web-1: alert closed", "Disk no longer mounted\nWas open 11:05–11:12 (7 min)"},
		{"ru", "disk", "/data", "mount gone", "/data на web-1: оповещение закрыто", "Диск больше не смонтирован\nБыло открыто 11:05–11:12 (7 мин)"},
		{"en", "disk_temp", "nvme0", "sensor gone", "nvme0 on web-1: alert closed", "Sensor no longer reported\nWas open 11:05–11:12 (7 min)"},
		{"ru", "cpu_temp", "CPU", "back to normal", "Температура процессора на web-1 снова в норме", "Длилось 11:05–11:12 (7 мин)"},
		{"ru", "backup_failed", "", "backup succeeded", "Бэкап web-1 снова выполняется", "Длилось 11:05–11:12 (7 мин)"},
	} {
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{
			Event: "resolved", Kind: tc.kind, Name: "web-1", Detail: tc.detail, Reason: tc.raw, Started: opened, At: resolve,
		})
		if title != tc.title || body != tc.body {
			t.Errorf("%s %s: %q / %q, want %q / %q", tc.lang, tc.raw, title, body, tc.title, tc.body)
		}
	}
	// With alerts on removed containers the same reason opens the incident.
	title, body := alerttext.New("en", "UTC").Message(alerttext.Alert{
		Event: "opened", Kind: "container_down", Name: "web-1", Detail: "api", Reason: "removed", Started: opened, At: opened,
	})
	if title != "Container api stopped on web-1" || body != "Reason: Container removed\nSince 11:05" {
		t.Errorf("an alert about a removed container: %q / %q", title, body)
	}
}

func TestS12_ALR_1_DomainTexts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, event, raw, title, body string }{
		{"en", "opened", "example.com expires in 1 days (2027-01-06)", "Domain registration of www.example.com:443 expires soon", "example.com expires in 1 day (6 Jan 2027)"},
		{"ru", "escalated", "example.com expires in 5 days (2027-01-06)", "Регистрация домена www.example.com:443 скоро истекает", "example.com истекает через 5 дней (6 янв 2027)"},
		{"ru", "escalated", "example.com expired on 2026-12-01", "Регистрация домена www.example.com:443 скоро истекает", "Регистрация example.com истекла 1 дек 2026"},
		{"en", "resolved", "example.com expires in 300 days (2027-10-12)", "Domain registration of www.example.com:443 renewed", "example.com expires in 300 days (12 Oct 2027)"},
	} {
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{Event: tc.event, Kind: "domain_expiry", Name: "www.example.com:443", Reason: tc.raw, Started: opened, At: opened})
		if title != tc.title || !strings.Contains(body, tc.body) {
			t.Errorf("%s %s %q: %q %q, want %q and %q", tc.lang, tc.event, tc.raw, title, body, tc.title, tc.body)
		}
	}
	title, _ := alerttext.New("ru", "UTC").Message(alerttext.Alert{Event: "resolved", Kind: "domain_expiry", Name: "n", Reason: "domain check off", Started: opened, At: resolve})
	if title != "n: оповещение закрыто" {
		t.Fatalf("a check switched off: %q", title)
	}
}

func TestS9_LNK_3_S9_LNK_4_BotReplies(t *testing.T) {
	t.Parallel()
	ru := alerttext.New("ru", "UTC")
	if got := ru.Linked("Клиент А"); got != "Готово. Watchet будет присылать в этот чат оповещения пространства «Клиент А»." {
		t.Fatalf("linked = %q", got)
	}
	en := alerttext.New(alerttext.TelegramLang("en-GB"), "UTC")
	for _, reply := range []string{en.Linked(""), en.LinkUsed(), en.LinkExpired(), en.LinkInvalid(), en.LinkLimit(), en.LinkForbidden(), en.BotHelp()} {
		if reply == "" || strings.ContainsAny(reply, "{}") {
			t.Fatalf("reply %q", reply)
		}
	}
	if alerttext.TelegramLang("ru-RU") != "ru" || alerttext.TelegramLang("") != "en" {
		t.Fatal("Telegram language mapping")
	}
	if alerttext.OpenLabel("") != "Open" || alerttext.OpenLabel("ru") != "Открыть в Watchet" {
		t.Fatal("open label")
	}
}

func TestS10_AL_1_HeartbeatTexts(t *testing.T) {
	t.Parallel()
	ru, en := alerttext.New("ru", "Europe/Moscow"), alerttext.New("en", "Europe/Moscow")
	beat := func(event, reason string) alerttext.Alert {
		return alerttext.Alert{
			Event: event, Kind: "heartbeat_down", Name: "Nightly", Workspace: "Client A", Severity: "critical",
			Reason: reason, Started: opened, At: resolve,
		}
	}
	for _, tc := range []struct {
		l           alerttext.Locale
		alert       alerttext.Alert
		title, body string
	}{
		{ru, beat("opened", "missed: no ping by 2026-12-16 11:00 UTC"), "Nightly: задача не отработала", "Причина: Нет пинга к 16 дек 14:00\n"},
		{en, beat("opened", "missed: no ping by 2026-12-16 11:00 UTC"), "Nightly is down", "Reason: No ping by 16 Dec 14:00\n"},
		{ru, beat("opened", "run did not finish"), "Nightly: задача не отработала", "Причина: Запуск не завершился за запас времени\n"},
		{en, beat("opened", "failure reported"), "Nightly is down", "Reason: The job reported a failure\n"},
		{ru, beat("opened", "failure reported: disk full\nexit 1"), "Nightly: задача не отработала", "Причина: Задача сообщила об ошибке: disk full\nexit 1\n"},
		{en, beat("resolved", "ping received"), "Nightly is up again", "Was down 14:05–14:12 (7 min)"},
		{ru, beat("resolved", "ping received"), "Nightly: задача снова работает", "Не работал 14:05–14:12 (7 мин)"},
	} {
		title, body := tc.l.Message(tc.alert)
		if title != tc.title || !strings.Contains(body, tc.body) {
			t.Errorf("%s %q: %q\n%s\nwant %q containing %q", tc.l.Lang(), tc.alert.Reason, title, body, tc.title, tc.body)
		}
	}
}

func TestS11_ERR_1_S2_PRB_6_CheckReasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, raw, want string }{
		{"en", "http: response headers too large", "The response headers are too large (over 64 KB)"},
		{"ru", "http: response headers too large", "Слишком большие заголовки ответа (больше 64 КБ)"},
		{"en", "egress: hub addresses unknown", "The hub could not find out its own addresses"},
		{"ru", "egress: hub addresses unknown", "Хаб не смог определить свои адреса"},
		{"en", "connect: failed", "Connection failed"},
		{"ru", "connect: failed", "Не удалось подключиться"},
		{"en", "ping: no reply", "No reply to ping"},
		{"ru", "ping: no reply", "Нет ответа на ping"},
		{"en", "ping: failed", "Ping failed"},
		{"ru", "ping: failed", "Ошибка ping"},
		{"en", "ping: not available on this hub", "Ping is not available on this hub"},
		{"ru", "ping: not available on this hub", "Ping недоступен на этом хабе"},
		{"en", "ping: IPv6 not available on this hub", "Ping over IPv6 is not available on this hub"},
		{"ru", "ping: IPv6 not available on this hub", "Ping по IPv6 недоступен на этом хабе"},
	} {
		_, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{Event: "point", Kind: "test", Name: "n", Reason: tc.raw, Started: opened, At: opened})
		if body != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.lang, tc.raw, body, tc.want)
		}
	}
}

func TestS23_ERR_1_ConditionReasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, raw, want string }{
		{"en", "condition 2 not met: json data.items[0].status equals", "Condition 2 is not met: expected that the JSON field data.items[0].status equals the set value"},
		{"ru", "condition 2 not met: json data.items[0].status equals", "Условие 2 не выполнено: ожидалось, что поле JSON data.items[0].status совпадает с заданным значением"},
		{"en", `condition 1 not met: json ["a b"].c not_exists`, `Condition 1 is not met: expected that the JSON field ["a b"].c does not exist`},
		{"ru", "condition 10 not met: header Cache-Control contains", "Условие 10 не выполнено: ожидалось, что заголовок Cache-Control содержит заданный текст"},
		{"en", "condition 3 not met: body not_contains", "Condition 3 is not met: expected that the body does not contain the set text"},
		{"ru", "condition 3 not met: body not_contains", "Условие 3 не выполнено: ожидалось, что тело ответа не содержит заданный текст"},
		{"en", "http: response is not JSON", "The response is not JSON"},
		{"ru", "http: response over 1 MiB", "Ответ больше 1 МБ, условия проверяют только меньшие"},
	} {
		_, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{Event: "point", Kind: "test", Name: "n", Reason: tc.raw, Started: opened, At: opened})
		if body != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.lang, tc.raw, body, tc.want)
		}
	}
}

func TestS22_ERR_1_DNSReasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, raw, want string }{
		{"en", "dns: query refused", "The DNS server refused the query"},
		{"ru", "dns: query refused", "DNS-сервер отклонил запрос"},
		{"en", "dns: server not found", "The name of the DNS server does not resolve"},
		{"ru", "dns: server not found", "Имя DNS-сервера не найдено"},
		{"en", "dns: alias not resolved by this server", "The name is an alias this DNS server does not resolve"},
		{"ru", "dns: alias not resolved by this server", "Имя указывает на другое (CNAME), а этот DNS-сервер его не разрешает"},
		{"en", "dns: expected A 1.1.1.1; got no record", "Expected A 1.1.1.1, got no record"},
		{"ru", "dns: expected A 1.1.1.1; got no record", "Ожидалось A: 1.1.1.1, получено: записи нет"},
		{"ru", "dns: expected A 1.1.1.1, 9.9.9.9 +2 more; got private address, 8.8.8.8", "Ожидалось A: 1.1.1.1, 9.9.9.9 и ещё 2, получено: приватный адрес, 8.8.8.8"},
		{"en", "dns: expected no TXT record; got v=spf1 -all", "Expected no TXT record, got v=spf1 -all"},
		{"ru", "dns: expected no TXT record; got v=spf1 -all", "Записи TXT быть не должно, получено: v=spf1 -all"},
	} {
		_, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{Event: "point", Kind: "test", Name: "n", Reason: tc.raw, Started: opened, At: opened})
		if body != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.lang, tc.raw, body, tc.want)
		}
	}
}

func TestS2_SSL_4_S9_MSG_2_S9_MSG_3_LinkedClosesTheAlert(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, title, reason string }{
		{"en", "example.com:443: alert closed", "Linked to a site\n"},
		{"ru", "example.com:443: оповещение закрыто", "Привязан к сайту\n"},
	} {
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{
			Event: "resolved", Kind: "ssl_unreachable",
			Name: "example.com:443", Reason: "linked", Started: opened, At: resolve,
		})
		if title != tc.title || !strings.HasPrefix(body, tc.reason) {
			t.Errorf("%s: %q %q", tc.lang, title, body)
		}
	}
}

func TestS14_ALR_1_BackupStorageTexts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, kind, event, raw, title, body string }{
		{
			"en", "backup_shrunk", "point", "Dump of 10 bytes is under half the median of the last 4 (3072 bytes)",
			"Dump of db shrank", "The dump is 10 B, under half the median of the last 4 (3.0 KB)",
		},
		{
			"ru", "backup_shrunk", "point", "Dump of 10 bytes is under half the median of the last 4 (3072 bytes)",
			"Дамп db уменьшился", "Дамп весит 10 Б: меньше половины медианы последних 4 (3,0 КБ)",
		},
		{
			"ru", "backup_target_proposed", "point", "Ann proposed to keep new dumps in bucket dumps at https://s3.example.com",
			"Предложена смена хранилища бэкапов в db", "Ann предлагает хранить новые дампы: бакет dumps на https://s3.example.com",
		},
		{
			"ru", "backup_target_review", "point", "Workspace Team proposed to keep new dumps in hub storage",
			"Смена хранилища бэкапов ждёт одобрения", "Пространство Team предлагает хранить новые дампы: хранилище хаба",
		},
		{
			"en", "backup_target_approved", "point", "Bob approved keeping new dumps in hub storage from 2026-12-16T11:00:00Z",
			"Backup storage change approved in db", "Bob approved keeping new dumps in hub storage from 16 Dec 14:00",
		},
		{
			"ru", "backup_target_cancelled", "point", "Ann cancelled keeping new dumps in bucket dumps at https://s3.example.com",
			"Отменена смена хранилища бэкапов в db", "Ann отменяет хранение новых дампов (бакет dumps на https://s3.example.com)",
		},
		{
			"ru", "backup_target_applied", "point", `New dumps now go to bucket "Off-site"`,
			"Хранилище бэкапов сменилось в db", "Новые дампы теперь хранятся: бакет «Off-site»",
		},
		{
			"ru", "backup_target_review", "point", `Workspace Team proposed to keep new dumps in bucket "Off-site" (dumps at https://s3.example.com)`,
			"Смена хранилища бэкапов ждёт одобрения",
			"Пространство Team предлагает хранить новые дампы: бакет «Off-site» (dumps на https://s3.example.com)",
		},
		{
			"ru", "backup_target_applied", "point", "New dumps now go to hub storage",
			"Хранилище бэкапов сменилось в db", "Новые дампы теперь хранятся: хранилище хаба",
		},
		{
			"ru", "backup_target_applied", "point",
			`New dumps now go to hub storage. The old repositories of some servers could not be read; run "sudo watchet-agent backup setup" again on: app, db`,
			"Хранилище бэкапов сменилось в db", "Новые дампы теперь хранятся: хранилище хаба. Старые репозитории части серверов прочитать не удалось; снова выполните «sudo watchet-agent backup setup» на серверах: app, db",
		},
		{
			"ru", "backup_target_key_replaced", "point", "Ann replaced the access key of bucket dumps at https://s3.example.com",
			"Заменён ключ доступа к хранилищу бэкапов в db", "Ann заменяет ключ доступа (бакет dumps на https://s3.example.com)",
		},
		{
			"ru", "backup_target_failed", "point", "The change to hub storage could not be applied: the current storage refused access",
			"Смена хранилища бэкапов не применяется в db", "Не удалось перейти на новое хранилище (хранилище хаба): текущее хранилище отказало в доступе.",
		},
		{"ru", "backup_check_failed", "resolved", "storage target changed", "db: оповещение закрыто", "Хранилище бэкапов сменилось"},
	} {
		title, body := alerttext.New(tc.lang, "Europe/Moscow").Message(alerttext.Alert{
			Event: tc.event, Kind: tc.kind, Name: "db", Reason: tc.raw, Started: opened, At: resolve,
		})
		if title != tc.title || !strings.Contains(body, tc.body) {
			t.Errorf("%s %s %q: %q\n%s\nwant %q containing %q", tc.lang, tc.kind, tc.raw, title, body, tc.title, tc.body)
		}
	}
}

func TestS3_THR_8_TemperatureReasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, kind, detail, raw, title, body string }{
		{"en", "cpu_temp", "CPU", "CPU at 84.2 °C for 5 min (threshold 80 °C)", "CPU overheating on web-1", "Reason: CPU at 84.2 °C for 5 min (limit 80 °C)"},
		{"ru", "disk_temp", "nvme0", "nvme0 at 71.5 °C for 5 min (threshold 70 °C)", "Диск nvme0 перегревается на web-1", "Причина: nvme0: 71,5 °C в течение 5 мин (порог 70 °C)"},
	} {
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{
			Event: "opened", Kind: tc.kind, Name: "web-1", Detail: tc.detail, Reason: tc.raw, Started: opened, At: opened,
		})
		if title != tc.title || !strings.HasPrefix(body, tc.body) {
			t.Errorf("%s: %q / %q, want %q / %q", tc.lang, title, body, tc.title, tc.body)
		}
	}
}

// Storage on an SFTP server is named by its name, for hub admins with its address; a failed run says what is wrong
// with the server.
func TestS19_TGT_6_S19_TGT_8_S19_STO_8_S19_SPC_2_SFTPStorageTexts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, kind, event, raw, title, body string }{
		{
			"ru", "backup_target_proposed", "point", `Ann proposed to keep new dumps in SFTP storage "NAS"`,
			"Предложена смена хранилища бэкапов в db", "Ann предлагает хранить новые дампы: SFTP-хранилище «NAS»",
		},
		{
			"ru", "backup_target_review", "point",
			`Workspace Team proposed to keep new dumps in SFTP storage "NAS" (nas.example.com:22, path backups/client)`,
			"Смена хранилища бэкапов ждёт одобрения",
			"Пространство Team предлагает хранить новые дампы: SFTP-хранилище «NAS» (nas.example.com:22, путь backups/client)",
		},
		{
			"en", "backup_target_applied", "point", `New dumps now go to SFTP storage "NAS"`,
			"Backup storage changed in db", `New dumps now go to SFTP storage "NAS"`,
		},
		{
			"ru", "backup_target_key_replaced", "point", `Ann replaced the sign-in of SFTP storage "NAS"`,
			"Заменён ключ доступа к хранилищу бэкапов в db", "Ann меняет вход на сервер (SFTP-хранилище «NAS»)",
		},
		{
			"ru", "backup_target_key_replaced", "point", `Ann accepted a new host key of SFTP storage "NAS"`,
			"Заменён ключ доступа к хранилищу бэкапов в db", "Ann принимает новый ключ хоста (SFTP-хранилище «NAS»)",
		},
		{
			"ru", "backup_target_failed", "point",
			`The change to hub storage could not be applied: the current storage shows another host key than the accepted one`,
			"Смена хранилища бэкапов не применяется в db", "ключ хоста текущего хранилища не совпадает с принятым",
		},
		{
			"ru", "backup_target_low", "opened", `SFTP storage "NAS" has 3072 of 102400 bytes free`,
			"Заканчивается место в хранилище бэкапов db", "SFTP-хранилище «NAS»: свободно 3,0 КБ из 100,0 КБ",
		},
		{
			"ru", "backup_failed", "opened", "no space is left on the SFTP server",
			"", "На SFTP-сервере закончилось место",
		},
		{
			"ru", "backup_failed", "opened", "the SFTP server shows another host key: accept it in the storage settings",
			"", "У SFTP-сервера другой ключ хоста: примите его в настройках хранилища",
		},
		{"ru", "backup_failed", "opened", "the SFTP server refused access", "", "SFTP-сервер отказал в доступе"},
		{
			"ru", "backup_failed", "opened", "the repository is not on the SFTP server: check that its disk is mounted",
			"", "На SFTP-сервере нет репозитория: проверьте, подключён ли его диск",
		},
		{
			"ru", "backup_read_access", "point", "Ann can read the backups of db until 10:00 UTC, and up to 09:00 UTC while the access is in use",
			"", "Ann может читать бэкапы db до 10:00 UTC, а пока доступом пользуются, до 09:00 UTC",
		},
		{
			"ru", "backup_bucket_unversioned", "opened", "versioning is off on the hub backup bucket",
			"В бакете бэкапов хаба выключено версионирование", "Удаления отклоняются, пока версионирование не включат",
		},
		{
			"ru", "backup_repository_missing", "opened", "the storage answers without the repository", "Бэкапов db нет в их хранилище",
			"Хранилище отвечает, но репозитория в нём нет: проверьте, подключён ли диск сервера и не опустела ли папка или бакет",
		},
		{
			"ru", "backup_failed", "opened", "the snapshot is not in the hub's storage",
			"", "Агент сообщил о бэкапе, но его снимка нет в хранилище хаба",
		},
		{
			"ru", "backup_unexpected_delete", "notice",
			"Backups younger than the minimum retention age are missing from the storage: 3",
			"", "Из хранилища пропали бэкапы моложе минимального срока хранения: 3",
		},
		{"ru", "backup_failed", "opened", "the SFTP server could not be reached", "", "Нет связи с SFTP-сервером"},
		{
			"ru", "backup_failed", "opened", "the network rules of the workspace do not allow the address of the SFTP server",
			"", "Сетевые правила пространства запрещают адрес SFTP-сервера",
		},
	} {
		title, body := alerttext.New(tc.lang, "Europe/Moscow").Message(alerttext.Alert{
			Event: tc.event, Kind: tc.kind, Name: "db", Reason: tc.raw, Started: opened, At: resolve,
		})
		if tc.title != "" && title != tc.title || !strings.Contains(body, tc.body) {
			t.Errorf("%s %s %q: %q\n%s\nwant %q containing %q", tc.lang, tc.kind, tc.raw, title, body, tc.title, tc.body)
		}
	}
}

func TestS24_SPK_3_S24_SPK_7_SpikeTexts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lang, event, raw, title, body string }{
		{
			"en", "opened", "80 events in the last hour, about 2 an hour before · cart.php", "Spike of an error in shop",
			"Reason: 80 events in the last hour, about 2 an hour before · cart.php\nSince 11:05",
		},
		{
			"ru", "opened", "80 events in the last hour, about 2 an hour before · cart.php", "Всплеск ошибки в shop",
			"Причина: Событий за последний час: 80, до этого в среднем 2 в час · cart.php\nС 11:05",
		},
		{"en", "resolved", "back to normal", "The error spike in shop is over", "Lasted 11:05–11:12 (7 min)"},
		{"ru", "resolved", "back to normal", "Всплеск ошибки в shop закончился", "Длилось 11:05–11:12 (7 мин)"},
		{"en", "resolved", "issue closed", "shop: alert closed", "The error was resolved, ignored or deleted\nWas open 11:05–11:12 (7 min)"},
		{"ru", "resolved", "issue closed", "shop: оповещение закрыто", "Ошибка решена, игнорируется или удалена\nБыло открыто 11:05–11:12 (7 мин)"},
	} {
		at := opened
		if tc.event == "resolved" {
			at = resolve
		}
		title, body := alerttext.New(tc.lang, "UTC").Message(alerttext.Alert{
			Event: tc.event, Kind: "error_spike", Name: "shop", Reason: tc.raw, Started: opened, At: at,
		})
		if title != tc.title || body != tc.body {
			t.Errorf("%s %s %s: %q / %q, want %q / %q", tc.lang, tc.event, tc.raw, title, body, tc.title, tc.body)
		}
	}
}
