package apptest

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestS1_TG_2_FakeBotAPIRecordsAndScripts(t *testing.T) {
	h := New(t, WithTelegram(), WithFakeNet(true))
	tg := h.Telegram()
	if tg == nil || tg.URL() == "" || !strings.HasPrefix(tg.URL(), "http://127.0.0.1:") {
		t.Fatalf("fake Bot API = %v", tg)
	}
	tg.Script(TelegramReply{Status: 429, RetryAfter: 7})
	post := func() (int, string) {
		resp, err := http.Post(tg.URL()+"/bot1:x/sendMessage", "application/json", strings.NewReader(`{"chat_id":"1"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := post(); code != 429 || !strings.Contains(body, `"retry_after":7`) {
		t.Fatalf("scripted reply = %d %s", code, body)
	}
	if code, _ := post(); code != 200 {
		t.Fatalf("default reply = %d", code)
	}
	reqs := tg.Requests()
	if len(reqs) != 2 || reqs[0].Path != "/bot1:x/sendMessage" || string(reqs[0].Body) != `{"chat_id":"1"}` {
		t.Fatalf("recorded = %+v", reqs)
	}
	h.SetOnline(false)
	if _, err := h.net.dial(t.Context(), "tcp", "x:1"); err == nil {
		t.Fatal("offline dial succeeded")
	}
	h.SetOnline(true)
	c, err := h.net.dial(t.Context(), "tcp", "x:1")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}
