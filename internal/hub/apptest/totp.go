package apptest

import (
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/auth"
)

// NextTOTPCode moves the fake clock to the next 30-second step and returns that step's code, so every code a test
// takes is one the hub has not accepted yet (S18-OTP-1).
func (h *Hub) NextTOTPCode(secret []byte) string {
	h.clock.Advance(30 * time.Second)
	return auth.TOTPCode(secret, auth.TOTPStep(h.clock.Now()))
}

// EnableTOTP turns on two-factor sign-in for the client's account through the API and returns the secret and the
// recovery codes.
func (h *Hub) EnableTOTP(c *Client) ([]byte, []string) {
	h.t.Helper()
	r := c.Do("POST", apiRoot+"/account/totp/setup", map[string]string{"password": c.password})
	if r.Status() != 200 {
		h.t.Fatalf("totp setup: %d %s", r.Status(), r.Code())
	}
	var setup struct{ Secret string }
	r.Decode(&setup)
	secret, err := auth.DecodeTOTPSecret(setup.Secret)
	if err != nil {
		h.t.Fatal(err)
	}
	r = c.Do("POST", apiRoot+"/account/totp/enable", map[string]string{"code": h.NextTOTPCode(secret)})
	if r.Status() != 200 {
		h.t.Fatalf("totp enable: %d %s", r.Status(), r.Code())
	}
	var out struct {
		Codes []string `json:"recovery_codes"`
	}
	r.Decode(&out)
	return secret, out.Codes
}

// LoginTOTP signs in with the password and then an authenticator code through the production endpoints.
func (h *Hub) LoginTOTP(email, password string, secret []byte) *Client {
	h.t.Helper()
	client := h.Anon()
	r := client.Do("POST", apiRoot+"/auth/login", map[string]string{"email": email, "password": password})
	var challenge struct{ Ticket string }
	r.Decode(&challenge)
	if r.Status() != 200 || challenge.Ticket == "" {
		h.t.Fatalf("totp login password step: %d %s", r.Status(), r.Code())
	}
	r = client.Do("POST", apiRoot+"/auth/login/totp", map[string]string{"ticket": challenge.Ticket, "code": h.NextTOTPCode(secret)})
	if r.Status() != 200 {
		h.t.Fatalf("totp login code step: %d %s", r.Status(), r.Code())
	}
	client.password = password
	return client
}

// ConfirmTOTP obtains a confirm token with the client's password and an authenticator code of secret.
func ConfirmTOTP(action, target string, secret []byte) ReqOption {
	return func(c *Client, req *http.Request) {
		c.hub.t.Helper()
		response := c.do(req.Context(), "POST", apiRoot+"/auth/confirm", map[string]string{
			"password": c.password, "action": action, "target": target, "code": c.hub.NextTOTPCode(secret),
		})
		if response.Status() != 200 {
			c.hub.t.Fatalf("fixture confirm: %d %s", response.Status(), response.Code())
		}
		var confirmation struct {
			Token string `json:"confirm_token"`
		}
		response.Decode(&confirmation)
		req.Header.Set("X-Watchet-Confirm", confirmation.Token)
	}
}
