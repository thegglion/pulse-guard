package desktop

import (
	"errors"
	"testing"
)

func TestPublishedVersionRequired(t *testing.T) {
	m := Manager{quit: func() {}, target: location{Version: "1.4.0"}}
	m.update = Update{Installed: "other", From: "1.4.0", Offered: true}
	m.get = func() (string, string, error) { return "v1.4.0", "asset", nil }
	m.check()
	if m.update.URL != "" || m.update.Offered || m.install() == nil {
		t.Fatal("unpublished copy treated as a release")
	}
	m.get = func() (string, string, error) { return "v" + Version, "asset", nil }
	m.check()
	if m.update.URL != "" || m.update.Offered {
		t.Fatal("offered this version again")
	}
	m.get = func() (string, string, error) { return "v99.3.0", "asset", nil }
	m.check()
	if m.update.URL == "" {
		t.Fatal("missing upgrade")
	}
	m.get = func() (string, string, error) { return "", "", errors.New("offline") }
	m.check()
	if m.update.URL != "" || m.update.Latest != "" || m.update.Problem == "" {
		t.Fatal("stale upgrade")
	}
}
func TestAutoInstallRequiresConsentAndIdle(t *testing.T) {
	m := Manager{dir: t.TempDir(), quit: func() {}, update: Update{Latest: "99.1.0", URL: "asset"}}
	calls := 0
	m.Idle = func() bool { calls++; return false }
	m.tryAutomatic()
	if calls != 0 {
		t.Fatal("default install")
	}
	if err := m.set("autoInstall", true); err != nil {
		t.Fatal(err)
	}
	m.tryAutomatic()
	if calls != 1 || m.update.Phase != "" {
		t.Fatal("must wait for idle")
	}
	m.update.Installed = "other"
	m.tryAutomatic()
	m.update.Installed = ""
	if err := m.set("dismiss", false); err != nil {
		t.Fatal(err)
	}
	m.tryAutomatic()
	if calls != 1 {
		t.Fatal("ignored second copy or dismissal")
	}
	if err := m.set("automatic", false); err != nil || m.prefs.AutoInstall {
		t.Fatal("manual mode")
	}
}
