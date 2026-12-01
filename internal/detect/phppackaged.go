package detect

import (
	"bufio"
	"bytes"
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
// years behind and full of CVEs it does not have. Those packages land in the
// system bin directories, or for Red Hat's own Software Collections under
// /opt/rh. Anything else under /opt or /usr/local, a control panel's build
// included, is upstream even when a package manager put it there
var distroBinDirs = []string{"/usr/bin", "/usr/sbin", "/bin", "/sbin", "/opt/rh/*/root/usr/bin", "/opt/rh/*/root/usr/sbin"}

// Variables so a test can point them at a fake system
var (
	dpkgInfoDir       = "/var/lib/dpkg/info"
	dpkgStatusPath    = "/var/lib/dpkg/status"
	hostOsReleasePath = SourceOsRelease
	rpmOwner          = queryRpmOwner
	rpmDatabaseDirs   = []string{"/var/lib/rpm", "/usr/lib/sysimage/rpm"}
)

// Sury ships php.net's point releases into the same system directories, from
// the Launchpad PPA as +deb.sury.org and from packages.sury.org as a dated
// git-buildpackage snapshot. No distribution's own revision looks like either
var suryRevisionRe = regexp.MustCompile(`deb\.sury\.org|\+0~\d{8}\.\d+\+[a-z]+[\d.]+~\d+\.gbp[0-9a-f]+$`)

// Remi follows upstream on Red Hat systems. Fedora's own release tag only
// matters when the system cannot say what it is
var upstreamRpmReleaseRe = regexp.MustCompile(`remi|\.fc\d+`)

// Red Hat's rebuilds and SUSE's enterprise and Leap releases. Fedora, Amazon
// Linux and the rolling openSUSE releases ship php.net's point releases
var backportingRpmIDs = map[string]bool{
	"rhel": true, "centos": true, "rocky": true, "almalinux": true, "ol": true, "cloudlinux": true,
	"sles": true, "sled": true, "sle-micro": true, "opensuse-leap": true,
}

var rollingSuseIDs = map[string]bool{"opensuse-tumbleweed": true, "opensuse-slowroll": true, "opensuse-microos": true}

type rpmAnswer int

const (
	rpmNotOwned rpmAnswer = iota
	rpmOwned
	rpmUnknown
)

// The characters the website accepts in a build
var packageBuildRe = regexp.MustCompile(`^[A-Za-z0-9.+~_-]{1,100}$`)

// distroPackageBuild says whether the distribution packaged the binary, and its
// package build, whose revision tells the website to judge it by the
// distribution rather than php.net, empty when that cannot be read
func distroPackageBuild(path, version string) (string, bool) {
	if !inDistroBinDir(path) {
		return "", false
	}
	if pkgVersion, owned := dpkgOwnerVersion(path); owned {
		if suryRevisionRe.MatchString(pkgVersion) {
			return "", false
		}
		return packageBuild(version, withoutEpoch(pkgVersion)), true
	}

	backports, known := rpmBackportingHost()
	if known && !backports {
		return "", false
	}

	versionRelease, answer := rpmOwner(path)
	switch answer {
	case rpmNotOwned:
		return "", false
	case rpmOwned:
		if upstreamRpmReleaseRe.MatchString(versionRelease) {
			return "", false
		}
		return packageBuild(version, versionRelease), true
	}
	// rpm could not answer, which on a system that backports would turn a
	// patched build into a false report, so it is left out
	return "", true
}

// A package build only counts when it names the binary's own release and a revision
func packageBuild(binaryVersion, build string) string {
	if !strings.HasPrefix(build, binaryVersion+"-") || !packageBuildRe.MatchString(build) {
		return ""
	}
	return build
}

// The website recognises a distribution's build by a revision after the
// release, which php.net never writes apart from -dev
var packagedPhpBuildRe = regexp.MustCompile(`^\d+\.\d+\.\d+-(.+)$`)

// IsDistroPackagedPhpBuild says whether a PHP build is a distribution package's
func IsDistroPackagedPhpBuild(build string) bool {
	match := packagedPhpBuildRe.FindStringSubmatch(strings.TrimSpace(build))
	return match != nil && match[1] != "dev"
}

func withoutEpoch(version string) string {
	if _, rest, found := strings.Cut(version, ":"); found {
		return rest
	}
	return version
}

func inDistroBinDir(path string) bool {
	dir := filepath.Dir(path)
	for _, pattern := range distroBinDirs {
		if matched, _ := filepath.Match(filepath.Clean(pattern), dir); matched {
			return true
		}
	}
	return false
}

// rpmBackportingHost reads the system's own description. Unknown when there is
// none, which leaves the decision to the package's release tag
func rpmBackportingHost() (backports, known bool) {
	fields := readOsRelease(hostOsReleasePath)
	if fields == nil {
		return false, false
	}
	id := fields["ID"]
	if rollingSuseIDs[id] {
		return false, true
	}
	if backportingRpmIDs[id] {
		return true, true
	}
	for _, like := range strings.Fields(fields["ID_LIKE"]) {
		if like == "rhel" || like == "centos" || like == "suse" {
			return true, true
		}
	}
	return false, true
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

// rpm keeps its database in a format only rpm reads, so this asks it for the
// owning package's version and release. Only its own not owned answer counts
// as one. A timeout, a locked or damaged database, or a database with no rpm
// to read it is unknown
func queryRpmOwner(path string) (string, rpmAnswer) {
	rpm, err := exec.LookPath("rpm")
	if err != nil {
		for _, dir := range rpmDatabaseDirs {
			if isDir(dir) {
				return "", rpmUnknown
			}
		}
		return "", rpmNotOwned
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, rpm, "-qf", "--queryformat", "%{VERSION}-%{RELEASE}\n", path)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Run(); err != nil {
		if bytes.Contains(stdout.Bytes(), []byte("is not owned by any package")) ||
			bytes.Contains(stderr.Bytes(), []byte("is not owned by any package")) {
			return "", rpmNotOwned
		}
		return "", rpmUnknown
	}

	release, _, _ := strings.Cut(strings.TrimSpace(stdout.String()), "\n")
	if release == "" {
		return "", rpmUnknown
	}
	return release, rpmOwned
}
