package detect

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// PHP installs side by side like .NET, one binary per line, and a machine is
// exposed to every one of them. Each SAPI links in the header PHP sends as
// X-Powered-By, so the version can be read off the binary without running it
var phpVersionMarker = []byte("X-Powered-By: PHP/")

// Room after the marker for the longest version string a build carries
const phpVersionTail = 64

const maxPhpBinaryBytes = 256 << 20

// Upstream only ever appends one of these to the release. A distribution
// appends its packaging revision instead, which says nothing about which
// php.net release the build is
var phpVersionRe = regexp.MustCompile(`^(\d+\.\d+\.\d+)(-dev|alpha\d+|beta\d+|RC\d+)?`)

var phpLineRe = regexp.MustCompile(`^\d+\.\d+`)

// php, php8.3, php83, and the same for php-fpm, which covers the CLI and FPM
// binaries every packager ships without picking up phpize or php-config
var phpBinaryNameRe = regexp.MustCompile(`^php(?:-fpm)?(?:\d+(?:\.\d+)?)?$`)

// Before 8.4 the Windows php.exe is a launcher and the engine DLL it loads
// carries the version
var phpEngineDllRe = regexp.MustCompile(`(?i)^php\d+(?:ts)?\.dll$`)

var unixPhpDirs = []string{
	"/usr/bin", "/usr/sbin",
	"/usr/local/bin", "/usr/local/sbin",
	"/opt/homebrew/bin", "/opt/homebrew/sbin",
	"/opt/local/bin", "/opt/local/sbin",
}

// Installs that keep one prefix per line, from Remi's collections and the
// hosting control panels to Homebrew's versioned formulas
var unixPhpGlobs = []string{
	"/opt/remi/php*/root/usr/bin/php",
	"/opt/remi/php*/root/usr/sbin/php-fpm",
	"/opt/cpanel/ea-php*/root/usr/bin/php",
	"/opt/cpanel/ea-php*/root/usr/sbin/php-fpm",
	"/opt/plesk/php/*/bin/php",
	"/opt/plesk/php/*/sbin/php-fpm",
	"/opt/alt/php*/usr/bin/php",
	"/usr/local/lsws/lsphp*/bin/php",
	"/usr/local/php*/bin/php",
	"/opt/php*/bin/php",
	"/opt/homebrew/opt/php*/bin/php",
	"/usr/local/opt/php*/bin/php",
	"/home/linuxbrew/.linuxbrew/opt/php*/bin/php",
	"/opt/rh/rh-php*/root/usr/bin/php",
}

// Version managers keep one install per version under the home directory, and
// put it on the PATH only from a shell profile
var homePhpGlobs = []string{
	".phpbrew/php/*/bin/php",
	".phpenv/versions/*/bin/php",
	".asdf/installs/php/*/bin/php",
	".local/share/mise/installs/php/*/bin/php",
	".config/herd-lite/bin/php",
}

var homePhpDirs = []string{
	"Library/Application Support/Herd/bin",
}

type phpInstall struct {
	Path    string
	Version string
	// The distribution's package build, empty for an upstream install
	Build string
}

// Swapped in tests, so a scan never reads whatever PHP the test machine has
var phpHostCandidates = phpCandidatePaths

func scanPhpHost(result *Result) {
	appendPhpHost(result, phpHostCandidates())
}

func appendPhpHost(result *Result, candidates []string) {
	var upstream, packaged, unreadable []phpInstall
	for _, path := range resolvedPaths(candidates) {
		version := phpInstallVersion(path)
		if version == "" {
			continue
		}
		install := phpInstall{Path: path, Version: version}
		build, isPackaged := distroPackageBuild(path, version)
		switch {
		case !isPackaged:
			upstream = append(upstream, install)
		case build != "":
			install.Build = build
			packaged = append(packaged, install)
		default:
			unreadable = append(unreadable, install)
		}
	}

	// A line has one row, and an upstream copy on it is the one php.net can judge
	upstreamLines := oldestPerPhpLine(upstream)
	appendPhpRows(result, upstreamLines, false)
	appendPhpRows(result, linesMissingFrom(oldestPerPhpLine(packaged), upstreamLines), true)

	if len(unreadable) > 0 {
		result.Uncertain = append(result.Uncertain, "PHP")
	}

	// Said out loud, since a PHP that is plainly installed and then missing
	// from the list reads as the scan failing to find it
	for _, install := range oldestPerPhpLine(unreadable) {
		result.Notes = append(result.Notes, "Not listing PHP "+install.Version+" ("+install.Path+"). "+
			"It is the distribution's own package, which takes backported fixes without changing its version, "+
			"and its package build could not be read, so comparing it with php.net would report fixes it already has. "+
			"Its updates come from the distribution.")
	}
}

func appendPhpRows(result *Result, installs []phpInstall, packaged bool) {
	for _, install := range installs {
		build := install.Build
		if build == "" {
			build = install.Version
		}
		result.Technologies = append(result.Technologies, Technology{
			Name:           "PHP",
			Version:        phpLine(install.Version),
			Kernel:         build,
			Category:       "Runtime",
			Source:         SourceHostPrefix + install.Path,
			DistroPackaged: packaged,
		})
	}
}

func linesMissingFrom(installs, taken []phpInstall) []phpInstall {
	lines := map[string]bool{}
	for _, install := range taken {
		lines[phpLine(install.Version)] = true
	}
	var out []phpInstall
	for _, install := range installs {
		if !lines[phpLine(install.Version)] {
			out = append(out, install)
		}
	}
	return out
}

// The same list has to come back whoever asks. On Linux and macOS the PATH is
// set by a shell profile the scheduled watch never reads, so a PHP found only
// through it would vanish from every sweep and the sweep would read that as
// the install moving. Windows keeps its PATH in the registry, which a
// scheduled task does read, and PHP there is often unzipped anywhere
func phpCandidatePaths() []string {
	if runtime.GOOS == "windows" {
		var paths []string
		if path, err := exec.LookPath("php"); err == nil {
			paths = append(paths, path)
		}
		return append(paths, globAll(windowsPhpGlobs())...)
	}

	var paths []string
	for _, dir := range unixPhpDirs {
		paths = append(paths, phpBinariesIn(dir)...)
	}
	paths = append(paths, globAll(unixPhpGlobs)...)

	home, err := os.UserHomeDir()
	if err != nil {
		return paths
	}
	for _, dir := range homePhpDirs {
		paths = append(paths, phpBinariesIn(filepath.Join(home, dir))...)
	}
	for _, pattern := range homePhpGlobs {
		paths = append(paths, globAll([]string{filepath.Join(home, pattern)})...)
	}
	return paths
}

func windowsPhpGlobs() []string {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	root := drive + `\`

	globs := []string{
		root + `php\php.exe`,
		root + `php*\php.exe`,
		root + `tools\php*\php.exe`,
		root + `xampp\php\php.exe`,
		root + `laragon\bin\php\*\php.exe`,
		root + `wamp64\bin\php\*\php.exe`,
		root + `wamp\bin\php\*\php.exe`,
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if dir := os.Getenv(key); dir != "" {
			globs = append(globs, filepath.Join(dir, "PHP", "php.exe"), filepath.Join(dir, "PHP", "*", "php.exe"))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		globs = append(globs,
			filepath.Join(home, "scoop", "apps", "php*", "current", "php.exe"),
			filepath.Join(home, ".config", "herd", "bin", "php*", "php.exe"))
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		globs = append(globs, filepath.Join(local, "Microsoft", "WinGet", "Packages", "PHP.PHP*", "php.exe"))
	}
	return globs
}

func phpBinariesIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		if phpBinaryNameRe.MatchString(entry.Name()) {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths
}

func globAll(patterns []string) []string {
	var paths []string
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		paths = append(paths, matches...)
	}
	return paths
}

// resolvedPaths follows symlinks so /usr/bin/php, its alternatives link and
// the php8.3 it lands on are read once, and so the package lookup sees the
// path the package manager recorded
func resolvedPaths(paths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, path := range paths {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		path = filepath.Clean(path)
		if seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	return out
}

func phpInstallVersion(path string) string {
	if version := phpBinaryVersion(path); version != "" {
		return version
	}
	if !strings.EqualFold(filepath.Ext(path), ".exe") {
		return ""
	}
	if engine := phpEngineFor(path); engine != "" {
		return phpBinaryVersion(engine)
	}
	return ""
}

// phpEngineFor finds the engine DLL the launcher loads. A release unzipped
// over an older one leaves the old engine beside the new, so the DLL php.exe
// names is the one that counts. One that names none is only trusted when a
// single engine sits beside it
func phpEngineFor(exe string) string {
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var engines []string
	for _, entry := range entries {
		if phpEngineDllRe.MatchString(entry.Name()) {
			engines = append(engines, entry.Name())
		}
	}

	content, ok := readCapped(exe)
	if !ok {
		return ""
	}
	launcher := asciiLower(content)

	var named []string
	for _, engine := range engines {
		if strings.Contains(launcher, asciiLower(engine)) {
			named = append(named, engine)
		}
	}

	switch {
	case len(named) == 1:
		return filepath.Join(dir, named[0])
	case len(named) == 0 && len(engines) == 1:
		return filepath.Join(dir, engines[0])
	}
	return ""
}

// Only the letters, since the bytes of a binary are not text
func asciiLower(value string) string {
	out := []byte(value)
	for i, b := range out {
		if b >= 'A' && b <= 'Z' {
			out[i] = b + 'a' - 'A'
		}
	}
	return string(out)
}

// phpBinaryVersion streams the file rather than reading it whole, since a
// static build runs to tens of megabytes. Each read keeps the last few bytes
// of the one before, so a marker split across two reads is still found
func phpBinaryVersion(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPhpBinaryBytes {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()

	const chunk = 1 << 20
	tail := len(phpVersionMarker) + phpVersionTail
	buf := make([]byte, 0, chunk+tail)

	for {
		start := len(buf)
		buf = buf[:start+chunk]
		n, err := io.ReadFull(file, buf[start:])
		buf = buf[:start+n]
		done := err != nil

		// A marker in the carried tail may not have its whole version yet, so
		// it waits for the next read unless there is none
		if at := bytes.Index(buf, phpVersionMarker); at >= 0 && (done || at < len(buf)-tail) {
			return parsePhpVersion(buf[at+len(phpVersionMarker):])
		}
		if done {
			return ""
		}
		buf = append(buf[:0], buf[len(buf)-tail:]...)
	}
}

func parsePhpVersion(raw []byte) string {
	end := 0
	for end < len(raw) && end < phpVersionTail && isVersionByte(raw[end]) {
		end++
	}
	match := phpVersionRe.FindStringSubmatch(string(raw[:end]))
	if match == nil {
		return ""
	}
	return match[1] + match[2]
}

func isVersionByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '.' || b == '-' || b == '+' || b == '~'
}

func phpLine(version string) string {
	return phpLineRe.FindString(version)
}

// oldestPerPhpLine keeps one install per line, newest line first. Two installs
// of one line are separate copies with nothing rolling one forward onto the
// other, so the older build is the one that decides what the line is exposed to
func oldestPerPhpLine(installs []phpInstall) []phpInstall {
	best := map[string]phpInstall{}
	for _, install := range installs {
		line := phpLine(install.Version)
		current, seen := best[line]
		if !seen || comparePhpBuilds(install.Version, current.Version) < 0 {
			best[line] = install
		}
	}

	out := make([]phpInstall, 0, len(best))
	for _, install := range best {
		out = append(out, install)
	}
	sort.Slice(out, func(i, j int) bool {
		return comparePhpBuilds(phpLine(out[i].Version), phpLine(out[j].Version)) > 0
	})
	return out
}

// comparePhpBuilds orders by the numeric release, with a prerelease or dev
// build sitting below the release it leads to
func comparePhpBuilds(a, b string) int {
	releaseA, suffixA := splitPhpBuild(a)
	releaseB, suffixB := splitPhpBuild(b)
	if order := compareNumericParts(releaseA, releaseB); order != 0 {
		return order
	}
	switch {
	case suffixA == suffixB:
		return 0
	case suffixA == "":
		return 1
	case suffixB == "":
		return -1
	}
	return strings.Compare(suffixA, suffixB)
}

func splitPhpBuild(version string) (release, suffix string) {
	match := phpVersionRe.FindStringSubmatch(version)
	if match == nil {
		return version, ""
	}
	return match[1], match[2]
}

// The official php image is php.net's own build, so its tag names an upstream
// release. A tag carrying only the major, or no number at all, floats across
// lines and names none of them, and a prerelease tag is not one somebody runs
var phpImageTagRe = regexp.MustCompile(`^(\d+\.\d+)(\.\d+)?(?:-|$)`)

func addPhpImage(result *Result, tag string) {
	match := phpImageTagRe.FindStringSubmatch(tag)
	if match == nil {
		return
	}
	build := ""
	if match[2] != "" {
		build = match[1] + match[2]
	}
	result.Technologies = append(result.Technologies, Technology{
		Name:     "PHP",
		Version:  match[1],
		Kernel:   build,
		Category: "Runtime",
		Source:   "Dockerfile",
	})
}
