package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/testkit"
)

// An address for messages that is none sends nothing; the page on health says
// so and shows nothing of it, as it may hold a secret (AUDIT.md 9).
func TestNotifyAddressNoneOnHealth(t *testing.T) {
	const secret = "s3cret-key"
	for name, want := range map[string]string{
		"de": "Die Adresse ist keine http- oder https-Adresse",
		"en": "The address is no http or https address",
	} {
		t.Run(name, func(t *testing.T) {
			config(t, testkit.Folders(t), true)
			t.Setenv(notifyEnv, "apprise://"+secret)
			body := healthShown(t, name)
			if !strings.Contains(body, want) {
				t.Errorf("no %q", want)
			}
			if strings.Contains(body, secret) {
				t.Error("the page shows the address")
			}
		})
	}
}

// healthShown is the page on health as a signed-in reader of this language
// gets it.
func healthShown(t *testing.T, language string) string {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	if err := a.health.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := a.auth.SetPassword(rebuildPassword); err != nil {
		t.Fatal(err)
	}
	token, err := a.auth.SignIn(auth.Sender{Name: "test"}, rebuildPassword)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/gesundheit", nil)
	req.Header.Set("Accept-Language", language)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: token})
	answer := httptest.NewRecorder()
	a.pages(repos.NewPulse(a.db)).ServeHTTP(answer, req)
	if answer.Code != http.StatusOK {
		t.Fatal(answer.Code)
	}
	return answer.Body.String()
}

// The addresses of the owner reach the transport, which tells the page on
// health by them which service answered.
func TestOpenKeepsAddresses(t *testing.T) {
	config(t, testkit.Folders(t), true)
	settingsText(t, func(old string) string {
		return "navidrome: http://navi.lan:4533\nmusicbrainz: {url: 'http://mirror.lan:5000/ws/2/'}\n" + old
	})
	t.Setenv(navidromeUserEnv, "ann")
	t.Setenv(navidromePasswordEnv, "x")
	t.Setenv(notifyEnv, "http://apprise.lan/notify/key")
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()

	heard := ear{hosts: hostsOf(a)}
	for address, want := range map[string]model.OutsideService{
		"http://mirror.lan:5000/ws/2/release": model.ServiceMusicBrainz,
		"http://navi.lan:4533/rest/ping":      model.ServiceNavidrome,
		"http://apprise.lan/notify/key":       model.ServiceNotify,
	} {
		at, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := heard.name(at); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}
