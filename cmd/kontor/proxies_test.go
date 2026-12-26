package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// The server believes the proxies of trusted_proxies who is signing in.
func TestServeTrustedProxies(t *testing.T) {
	const password = "harbour lights"
	config(t, testkit.Folders(t), false)
	settingsText(t, func(text string) string { return text + "\ntrusted_proxies: [127.0.0.1]\n" })
	address := listensFree(t)
	a := opened(t)
	if err := a.auth.SetPassword(password); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := served(ctx, a)
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, "the server", func() bool { return healthy(ctx, address) == nil })

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	signIn := func(sender, password string) int {
		t.Helper()
		form := url.Values{"passwort": {password}}
		req, _ := http.NewRequest(http.MethodPost, "http://"+address+"/anmelden", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", sender)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for range 5 {
		signIn("203.0.113.7", "wrong one!")
	}
	if got := signIn("198.51.100.4", password); got != http.StatusSeeOther {
		t.Errorf("another sender: %d, want 303", got)
	}
}
