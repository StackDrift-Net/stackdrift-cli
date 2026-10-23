package detect

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Debian, Ubuntu, Red Hat and SUSE backport fixes into their PHP under the
// version they first shipped, so their build compared against php.net reads as
// years behind and full of CVEs it does not have. Those packages always land in
// the system bin directories. Anything under /opt or /usr/local, a control
// panel's build included, is upstream even when a package manager put it there
var distroBinDirs = []string{"/usr/bin", "/usr/sbin", "/bin", "/sbin"}

// Variables so a test can point them at a fake package database
var (
	dpkgInfoDir    = "/var/lib/dpkg/info"
	dpkgStatusPath = "/var/lib/dpkg/status"
	rpmRelease     = queryRpmRelease
)

// Sury ships php.net's point releases into the same system directories, from
// the Launchpad PPA as +deb.sury.org and from packages.sury.org as a dated
// git-buildpackage snapshot. No distribution's own revision looks like either
var suryRevisionRe = regexp.MustCompile(`deb\.sury\.org|\+0~\d{8}\.\d+\+[a-z]+[\d.]+~\d+\.gbp[0-9a-f]+$`)

// Remi follows upstream on Red Hat systems, and Fedora's own packages do too
var upstreamRpmReleaseRe = regexp.MustCompile(`remi|\.fc\d+`)

func distroPackagedPhp(path string) bool {
	if !inDistroBinDir(path) {
		return false
	}
	if version, owned := dpkgOwnerVersion(path); owned {
		return !suryRevisionRe.MatchString(version)
	}
	if release, owned := rpmRelease(path); owned {
		return !upstreamRpmReleaseRe.MatchString(release)
	}
	return false
}

func inDistroBinDir(path string) bool {
	dir := filepath.Dir(path)
	for _, bin := range distroBinDirs {
		if dir == filepath.Clean(bin) {
			return true
		}
	}
	return false
}

// dpkgOwnerVersion finds the package whose file list names the binary, then
// that package's installed version. Only the php packages are read, since
// those are the only ones that ship a PHP binary. A package that owns the file
// but whose version cannot be read still counts as owned, so an unreadable
// status file errs towards leaving a distribution build out
func dpkgOwnerVersion(path string) (string, bool) {
	lists, _ := filepath.Glob(filepath.Join(dpkgInfoDir, "php*.list"))
	for _, list := range lists {
		if !listNames(list, path) {
			continue
		}
		pkg := strings.TrimSuffix(filepath.Base(list), ".list")
		pkg, _, _ = strings.Cut(pkg, ":")
		return dpkgVersion(pkg), true
	}
	return "", false
}

func listNames(list, path string) bool {
	file, err := os.Open(list)
	if err != nil {
		return false
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if scanner.Text() == path {
			return true
		}
	}
	return false
}

// The status file runs to megabytes on a desktop, so it is streamed a stanza
// at a time rather than read whole
func dpkgVersion(pkg string) string {
	file, err := os.Open(dpkgStatusPath)
	if err != nil {
		return ""
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	current := ""
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			current = ""
			continue
		}
		if name, found := strings.CutPrefix(line, "Package: "); found {
			current = name
			continue
		}
		if version, found := strings.CutPrefix(line, "Version: "); found && current == pkg {
			return version
		}
	}
	return ""
}

// rpm keeps its database in a format only rpm reads, so this asks it. A file no
// package owns makes rpm exit non-zero, which is the not owned answer
func queryRpmRelease(path string) (string, bool) {
	rpm, err := exec.LookPath("rpm")
	if err != nil {
		return "", false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	output, err := exec.CommandContext(ctx, rpm, "-qf", "--queryformat", "%{RELEASE}\n", path).Output()
	if err != nil {
		return "", false
	}
	release, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return release, release != ""
}
