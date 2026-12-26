package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/settings"
)

func TestOIDCSettings(t *testing.T) {
	const folders = "inbox: /a\nlibrary: /b\ntrash: /c\n"
	load := func(oidc string) (settings.Settings, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, settings.FileName), []byte(folders+oidc), 0o600); err != nil {
			t.Fatal(err)
		}
		return settings.Load(dir)
	}

	for text, ok := range map[string]bool{
		"": true,
		"oidc: { issuer: 'https://auth.example.org/a/', client_id: kontor, url: 'https://kontor.example.org' }": true,
		"oidc: { issuer: 'http://127.0.0.1:9000', client_id: kontor, url: 'http://nas:8080/' }":                 true,
		"oidc: { issuer: 'http://auth.example.org', client_id: kontor, url: 'https://kontor.example.org' }":     false,
		"oidc: { issuer: 'https://auth.example.org', url: 'https://kontor.example.org' }":                       false,
		"oidc: { issuer: 'https://auth.example.org', client_id: kontor }":                                       false,
		"oidc: { allowed: [ann] }": false,
		"oidc: { issuer: 'https://auth.example.org', client_id: kontor, url: 'https://example.org/kontor' }": false,
		"oidc: { issuer: 'https://auth.example.org', client_id: kontor, url: 'https://kontor.org?x=1' }":     false,
		"oidc: { issuer: 'https://auth.example.org', client_id: kontor, url: 'kontor.example.org' }":         false,
		"oidc: { issuer: 'https://auth.example.org', client_id: kontor, url: 'https://k.org', secret: x }":   false,
	} {
		if _, err := load(text); (err == nil) != ok {
			t.Errorf("%q: %v", text, err)
		}
	}

	set, err := load("oidc: { issuer: 'https://auth.example.org', client_id: kontor, url: 'https://k.org/' }")
	if err != nil {
		t.Fatal(err)
	}
	if got := set.OIDC.Return(); got != "https://k.org/anmelden/oidc/zurueck" {
		t.Error(got)
	}
}
