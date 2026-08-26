package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StackDrift-Net/stackdrift-cli/internal/config"
)

// The desktop entry is the only arming path on a machine whose home is not
// readable when the user manager starts, so what it runs is the behaviour

func TestAutostartEntry_Interval_StartsTheTimer(t *testing.T) {
	got := autostartEntry(config.IntervalDaily)

	if !strings.Contains(got, "systemctl --user start "+Name+".timer") {
		t.Fatalf("expected the timer armed, got %q", got)
	}
}

// Realtime has no timer, the resident service is the unit to start
func TestAutostartEntry_Realtime_StartsTheServiceInstead(t *testing.T) {
	got := autostartEntry(config.IntervalRealtime)

	if !strings.Contains(got, "systemctl --user start "+Name+".service") {
		t.Fatalf("expected the resident service started, got %q", got)
	}
	if strings.Contains(got, Name+".timer") {
		t.Fatalf("realtime installs no timer so nothing may arm one, got %q", got)
	}
}

// The wait belongs to the entry, never to the install, which has to return
func TestAutostartEntry_Always_DelaysBeforeArming(t *testing.T) {
	got := autostartEntry(config.IntervalDaily)

	if !strings.Contains(got, "sleep 300") {
		t.Fatalf("expected a 300s delay before arming, got %q", got)
	}
	if strings.Index(got, "sleep 300") > strings.Index(got, "systemctl --user start") {
		t.Fatalf("the delay has to precede the start, got %q", got)
	}
}

// A manager that came up before the home was readable holds no unit for it, so
// arming without a reload starts nothing
func TestAutostartEntry_Always_ReloadsBeforeArming(t *testing.T) {
	got := autostartEntry(config.IntervalDaily)

	reload, arm := strings.Index(got, "daemon-reload"), strings.Index(got, "--user start")
	if reload < 0 {
		t.Fatalf("expected a daemon-reload, got %q", got)
	}
	if reload > arm {
		t.Fatalf("the reload has to precede the start, got %q", got)
	}
}

// Session managers only read entries that declare themselves an application
func TestAutostartEntry_Always_IsAValidDesktopEntry(t *testing.T) {
	got := autostartEntry(config.IntervalDaily)

	for _, required := range []string{"[Desktop Entry]", "Type=Application", "Exec="} {
		if !strings.Contains(got, required) {
			t.Fatalf("missing %q, got %q", required, got)
		}
	}
}

func TestWriteAutostart_NoDirectory_CreatesIt(t *testing.T) {
	home := t.TempDir()

	if err := writeAutostart(home, config.IntervalDaily); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(autostartPath(home)); err != nil {
		t.Fatalf("expected the entry written, got %v", err)
	}
}

func TestRemoveAutostart_Installed_RemovesIt(t *testing.T) {
	home := t.TempDir()
	if err := writeAutostart(home, config.IntervalDaily); err != nil {
		t.Fatal(err)
	}

	if err := removeAutostart(home); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(autostartPath(home)); !os.IsNotExist(err) {
		t.Fatalf("expected the entry gone, got %v", err)
	}
}

// Uninstall runs on machines that never had one, and that is not a failure
func TestRemoveAutostart_NotInstalled_Succeeds(t *testing.T) {
	if err := removeAutostart(t.TempDir()); err != nil {
		t.Fatalf("removing an absent entry is not an error, got %v", err)
	}
}

// XDG puts autostart under the config directory, not beside the units
func TestAutostartPath_Always_SitsInTheXdgAutostartDirectory(t *testing.T) {
	got := autostartPath("/home/u")

	if want := filepath.Join("/home/u", ".config", "autostart"); filepath.Dir(got) != want {
		t.Fatalf("expected %q, got %q", want, filepath.Dir(got))
	}
}
