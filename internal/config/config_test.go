package config

import "testing"

func TestInsecureCookies(t *testing.T) {
	for base, want := range map[string]bool{
		"https://app.example.com":     false,
		"http://localhost:8080":       false,
		"http://app.localhost:8080":   false,
		"http://127.0.0.1:8080":       false,
		"http://[::1]:8080":           false,
		"http://192.168.4.66:8191":    true,
		"http://ubuntubox.local:8191": true,
		"http://app.example.com":      true,
		"":                            false,
	} {
		if got := (Config{BaseURL: base}).InsecureCookies(); got != want {
			t.Errorf("InsecureCookies(%q) = %v, want %v", base, got, want)
		}
	}
}
