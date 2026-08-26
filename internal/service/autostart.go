package service

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/StackDrift-Net/stackdrift-cli/internal/config"
)

// The second arming path, for the machine lingering alone cannot serve.
//
// Lingering starts the user manager at boot, which is what gives a headless
// server a timer with nobody logged in, and it is the only path that works
// there. But the manager reads its units and its timers.target.wants at that
// moment, so on a machine whose home is not readable until someone logs in the
// unit is absent from the graph and the timer is never armed. It reports
// enabled the whole time, because that is read back off the disk symlink.
// timers.target is already active by then and will not retroactively pull in a
// want, so no later reload arms it either, and the sweep simply never runs.
//
// This entry is written on every install rather than only where that applies.
// Deciding would mean probing the filesystem for encryption, and starting an
// already armed timer is a no-op, so the check would buy nothing and could be
// wrong. A headless server never reads the file at all, since XDG autostart
// belongs to the desktop session.
//
// The delay is the entry's, never the install's. Installing has to return.
const (
	autostartName         = "stackdrift-arm-watch.desktop"
	autostartDelaySeconds = 300
)

func autostartPath(home string) string {
	return filepath.Join(home, ".config", "autostart", autostartName)
}

// autostartEntry arms whichever unit the interval actually installs. Realtime
// writes no timer, so arming one would start nothing
func autostartEntry(interval string) string {
	unit := Name + ".timer"
	if interval == config.IntervalRealtime {
		unit = Name + ".service"
	}

	// The reload matters as much as the start. A manager that came up before
	// the home was readable holds no unit under this name, so arming without
	// re-reading the directory first starts nothing
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Arm StackDrift watch
Comment=Starts the StackDrift watcher %d seconds after login
Exec=sh -c "sleep %d; systemctl --user daemon-reload; systemctl --user start %s"
Terminal=false
NoDisplay=false
X-GNOME-Autostart-enabled=true
`, autostartDelaySeconds, autostartDelaySeconds, unit)
}

func writeAutostart(home, interval string) error {
	return writeFile(autostartPath(home), autostartEntry(interval))
}

// removeAutostart treats an absent entry as done, uninstall runs on machines
// that never had one
func removeAutostart(home string) error {
	if err := os.Remove(autostartPath(home)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
