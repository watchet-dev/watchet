package auth

import (
	"net/http"
	"time"
)

func cookieName(secure bool) string {
	if secure {
		return "__Host-wt_session"
	}
	return "wt_session"
}

// ReadCookie reads only the cookie matching the effective public origin.
func ReadCookie(r *http.Request, secure bool) string {
	c, err := r.Cookie(cookieName(secure))
	if err != nil {
		return ""
	}
	return c.Value
}

// WriteCookie sets the session cookie or clears it when token is empty.
func WriteCookie(w http.ResponseWriter, secure bool, token string, remaining time.Duration) {
	age := int(min(remaining, sessionAbsolute) / time.Second)
	if token == "" || age <= 0 {
		age = -1
	}
	cookie := &http.Cookie{
		Name: cookieName(secure), Value: token, Path: "/", MaxAge: age,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
	cookie.Secure = secure
	http.SetCookie(w, cookie)
}
