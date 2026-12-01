package detect

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// realTempDir resolves the temp dir, since the scan compares resolved paths
// and on macOS the temp dir sits behind a link
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// writePhpBinary stands in for a real build, with the version marker NUL
// terminated in the middle of padding the way it sits in .rodata
func writePhpBinary(t *testing.T, path, version string, padding int) {
	t.Helper()
	var content bytes.Buffer
	content.Write(bytes.Repeat([]byte{0x7f}, padding))
	content.WriteString("X-Powered-By: PHP/" + version + "\x00")
	content.Write(bytes.Repeat([]byte{0x01}, 4096))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content.Bytes(), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestPhpBinaryVersion_MarkerInBinary_ReadsTheBuild(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, path, "8.3.14", 1000)

	if got := phpBinaryVersion(path); got != "8.3.14" {
		t.Fatalf("expected 8.3.14, got %q", got)
	}
}

func TestPhpBinaryVersion_MarkerSplitAcrossReads_StillRead(t *testing.T) {
	for _, offset := range []int{-20, -5, 0, 3} {
		path := filepath.Join(realTempDir(t), "php")
		writePhpBinary(t, path, "8.4.27", 1<<20+offset)

		if got := phpBinaryVersion(path); got != "8.4.27" {
			t.Fatalf("offset %d: expected 8.4.27, got %q", offset, got)
		}
	}
}

func TestPhpBinaryVersion_MarkerAtTheVeryEnd_StillRead(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	content := append(bytes.Repeat([]byte{0x7f}, 1<<20-10), []byte("X-Powered-By: PHP/8.2.34")...)
	if err := os.WriteFile(path, content, 0o755); err != nil {
		t.Fatal(err)
	}

	if got := phpBinaryVersion(path); got != "8.2.34" {
		t.Fatalf("expected 8.2.34, got %q", got)
	}
}

func TestPhpBinaryVersion_DistroRevision_KeepsTheUpstreamRelease(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, path, "8.1.2-1ubuntu2.28", 10)

	if got := phpBinaryVersion(path); got != "8.1.2" {
		t.Fatalf("expected 8.1.2, got %q", got)
	}
}

func TestPhpBinaryVersion_ReleaseCandidate_KeepsTheSuffix(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, path, "8.6.0RC3", 10)

	if got := phpBinaryVersion(path); got != "8.6.0RC3" {
		t.Fatalf("expected 8.6.0RC3, got %q", got)
	}
}

func TestPhpBinaryVersion_NoMarker_ReportsNothing(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	write(t, filepath.Dir(path), "php", "#!/bin/sh\nexec /usr/bin/php8.3 \"$@\"\n")

	if got := phpBinaryVersion(path); got != "" {
		t.Fatalf("expected nothing from a wrapper script, got %q", got)
	}
}

func TestPhpBinaryVersion_MarkerWithNoVersion_ReportsNothing(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, path, "", 10)

	if got := phpBinaryVersion(path); got != "" {
		t.Fatalf("expected nothing, got %q", got)
	}
}

func TestPhpInstallVersion_LauncherNamingNoEngineBesideOne_ReadsThatEngine(t *testing.T) {
	dir := realTempDir(t)
	write(t, dir, "php.exe", "MZ launcher with no version in it")
	writePhpBinary(t, filepath.Join(dir, "php7ts.dll"), "7.4.33", 10)

	if got := phpInstallVersion(filepath.Join(dir, "php.exe")); got != "7.4.33" {
		t.Fatalf("expected 7.4.33 from the engine DLL, got %q", got)
	}
}

// A release unzipped over an older one leaves the old engine behind, and it
// sorts first
func TestPhpInstallVersion_StaleEngineBeside_ReadsTheEngineTheLauncherNames(t *testing.T) {
	dir := realTempDir(t)
	write(t, dir, "php.exe", "MZ imports php7ts.dll and nothing else")
	writePhpBinary(t, filepath.Join(dir, "php7.dll"), "7.3.33", 10)
	writePhpBinary(t, filepath.Join(dir, "php7ts.dll"), "7.4.33", 10)

	if got := phpInstallVersion(filepath.Join(dir, "php.exe")); got != "7.4.33" {
		t.Fatalf("expected the 7.4.33 engine php.exe loads, got %q", got)
	}
}

func TestPhpInstallVersion_LauncherNamingNoEngineBesideTwo_ReportsNothing(t *testing.T) {
	dir := realTempDir(t)
	write(t, dir, "php.exe", "MZ launcher with no engine name in it")
	writePhpBinary(t, filepath.Join(dir, "php7.dll"), "7.3.33", 10)
	writePhpBinary(t, filepath.Join(dir, "php7ts.dll"), "7.4.33", 10)

	if got := phpInstallVersion(filepath.Join(dir, "php.exe")); got != "" {
		t.Fatalf("expected no guess between two engines, got %q", got)
	}
}

func TestPhpInstallVersion_ExtensionDllBeside_IsNotReadAsTheEngine(t *testing.T) {
	dir := realTempDir(t)
	write(t, dir, "php.exe", "MZ launcher with no version in it")
	writePhpBinary(t, filepath.Join(dir, "php_xdebug.dll"), "7.4.33", 10)

	if got := phpInstallVersion(filepath.Join(dir, "php.exe")); got != "" {
		t.Fatalf("expected nothing, got %q", got)
	}
}

func TestPhpBinariesIn_MixedPhpTools_PicksOnlyCliAndFpm(t *testing.T) {
	dir := realTempDir(t)
	for _, name := range []string{"php", "php8.3", "php83", "php-fpm", "php-fpm8.3", "phpize", "php-config8.3", "phpdbg8.3", "php-cgi", "phpunit"} {
		write(t, dir, name, "")
	}

	var got []string
	for _, path := range phpBinariesIn(dir) {
		got = append(got, filepath.Base(path))
	}

	want := "php php-fpm php-fpm8.3 php8.3 php83"
	if strings.Join(got, " ") != want {
		t.Fatalf("expected %q, got %q", want, strings.Join(got, " "))
	}
}

func TestPhpHost_Install_ReportsLineAndBuildAsAHostEntry(t *testing.T) {
	path := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, path, "8.3.14", 10)

	result := &Result{}
	appendPhpHost(result, []string{path})

	php, ok := findTech(result.Technologies, "PHP")
	if !ok {
		t.Fatalf("expected PHP, got %+v", result.Technologies)
	}
	if php.Version != "8.3" || php.Kernel != "8.3.14" || php.Category != "Runtime" {
		t.Fatalf("expected Runtime 8.3 build 8.3.14, got %+v", php)
	}
	if php.Source != SourceHostPrefix+path || !IsHostSource(php.Source) {
		t.Fatalf("expected a host source naming the binary, got %q", php.Source)
	}
}

func TestPhpHost_LinkAndTarget_ReportedOnce(t *testing.T) {
	dir := realTempDir(t)
	target := filepath.Join(dir, "php8.3")
	writePhpBinary(t, target, "8.3.14", 10)
	link := filepath.Join(dir, "php")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks unavailable", err)
	}

	result := &Result{}
	appendPhpHost(result, []string{link, target})

	if got := techsNamed(result.Technologies, "PHP"); len(got) != 1 || got[0].Source != SourceHostPrefix+target {
		t.Fatalf("expected one entry naming the real binary, got %+v", got)
	}
}

func TestPhpHost_TwoBuildsOfOneLine_ReportsTheOlder(t *testing.T) {
	dir := realTempDir(t)
	newer := filepath.Join(dir, "a", "php")
	older := filepath.Join(dir, "b", "php")
	writePhpBinary(t, newer, "8.3.14", 10)
	writePhpBinary(t, older, "8.3.9", 10)

	result := &Result{}
	appendPhpHost(result, []string{newer, older})

	got := techsNamed(result.Technologies, "PHP")
	if len(got) != 1 || got[0].Kernel != "8.3.9" || got[0].Source != SourceHostPrefix+older {
		t.Fatalf("expected only the 8.3.9 copy, got %+v", got)
	}
}

func TestPhpHost_SeveralLines_EachReportedNewestFirst(t *testing.T) {
	dir := realTempDir(t)
	var paths []string
	for _, version := range []string{"7.4.33", "8.4.27", "8.2.35"} {
		path := filepath.Join(dir, version, "php")
		writePhpBinary(t, path, version, 10)
		paths = append(paths, path)
	}

	result := &Result{}
	appendPhpHost(result, paths)

	var lines []string
	for _, php := range techsNamed(result.Technologies, "PHP") {
		lines = append(lines, php.Version)
	}
	if strings.Join(lines, " ") != "8.4 8.2 7.4" {
		t.Fatalf("expected 8.4 8.2 7.4, got %v", lines)
	}
}

func TestPhpHost_UnreadableCandidate_IsSkipped(t *testing.T) {
	result := &Result{}
	appendPhpHost(result, []string{filepath.Join(realTempDir(t), "missing", "php")})

	if len(result.Technologies) != 0 || len(result.Notes) != 0 {
		t.Fatalf("expected nothing, got %+v %v", result.Technologies, result.Notes)
	}
}

func TestComparePhpBuilds_ReleasesAndPrereleases_OrderNumericallyWithPrereleasesBelow(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"8.3.9", "8.3.14", -1},
		{"8.3.14", "8.3.14", 0},
		{"8.6.0RC3", "8.6.0", -1},
		{"8.6.0", "8.6.0-dev", 1},
		{"8.10.0", "8.9.0", 1},
	}
	for _, c := range cases {
		if got := comparePhpBuilds(c.a, c.b); got != c.want {
			t.Errorf("comparePhpBuilds(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestDockerfile_OfficialPhpImage_ReportsTheLine(t *testing.T) {
	result := &Result{}
	detectDockerImage(result, "php:8.3-fpm-alpine")

	php, ok := findTech(result.Technologies, "PHP")
	if !ok || php.Version != "8.3" || php.Kernel != "" || php.Category != "Runtime" || php.Source != "Dockerfile" {
		t.Fatalf("expected PHP 8.3 with no build, got %+v", result.Technologies)
	}
}

func TestDockerfile_PhpImagePinnedToABuild_KeepsTheBuild(t *testing.T) {
	result := &Result{}
	detectDockerImage(result, "docker.io/library/php:8.3.14-apache")

	php, ok := findTech(result.Technologies, "PHP")
	if !ok || php.Version != "8.3" || php.Kernel != "8.3.14" {
		t.Fatalf("expected PHP 8.3 build 8.3.14, got %+v", result.Technologies)
	}
}

func TestDockerfile_PhpImageNamingNoLine_ReportsNothing(t *testing.T) {
	for _, image := range []string{"php", "php:latest", "php:8-cli", "php:fpm-alpine", "php:8.4.0RC1-cli", "php:${PHP_VERSION}-fpm"} {
		result := &Result{}
		detectDockerImage(result, image)

		if len(result.Technologies) != 0 {
			t.Errorf("%s: expected nothing, got %+v", image, result.Technologies)
		}
	}
}

func TestScan_DockerfileFromPhp_IsAProjectEntry(t *testing.T) {
	dir := realTempDir(t)
	write(t, dir, "Dockerfile", "FROM php:8.4-fpm AS base\nRUN docker-php-ext-install pdo_mysql\n")

	result, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}

	php, ok := findTech(result.Technologies, "PHP")
	if !ok || php.Version != "8.4" || IsHostSource(php.Source) {
		t.Fatalf("expected PHP 8.4 from the Dockerfile, got %+v", result.Technologies)
	}
}

func TestScan_ComposerRequiringPhp_DoesNotReportPhp(t *testing.T) {
	dir := realTempDir(t)
	write(t, dir, "composer.json", `{"require":{"php":"^8.2","laravel/framework":"^11.0"},"config":{"platform":{"php":"8.2.0"}}}`)

	result, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}

	if php, ok := findTech(result.Technologies, "PHP"); ok {
		t.Fatalf("expected no PHP from a version constraint, got %+v", php)
	}
}

// The image is its own install, so the machine's PHP must not lend it a build
func TestDedupe_FloatingPhpImageAndHostPhpOfOneLine_KeepsTheImageAsALine(t *testing.T) {
	merged := dedupeTechnologies([]Technology{
		{Name: "PHP", Version: "8.3", Category: "Runtime", Source: "Dockerfile"},
		{Name: "PHP", Version: "8.3", Kernel: "8.3.9", Category: "Runtime", Source: SourceHostPrefix + "/usr/local/bin/php"},
	})

	if len(merged) != 1 || merged[0].Source != "Dockerfile" || merged[0].Kernel != "" {
		t.Fatalf("expected the Dockerfile line with no build, got %+v", merged)
	}
}

func TestDedupe_ProjectRowAndHostRowOutsideDocker_StillShareTheBuild(t *testing.T) {
	merged := dedupeTechnologies([]Technology{
		{Name: ".NET Core SDK", Version: "8.0", Category: "Framework", Source: "csproj TargetFramework"},
		{Name: ".NET Core SDK", Version: "8.0", Kernel: "8.0.404", Category: "Framework", Source: SourceHostPrefix + "/usr/lib/dotnet"},
	})

	if len(merged) != 1 || merged[0].Kernel != "8.0.404" {
		t.Fatalf("expected the project row to pick up the installed build, got %+v", merged)
	}
}

func usePhpCandidates(t *testing.T, paths ...string) {
	t.Helper()
	previous := phpHostCandidates
	t.Cleanup(func() { phpHostCandidates = previous })
	phpHostCandidates = func() []string { return paths }
}

func TestScan_FloatingPhpImageWithHostPhpOfOneLine_SendsNoHostBuild(t *testing.T) {
	binary := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, binary, "8.3.9", 10)
	usePhpCandidates(t, binary)
	dir := realTempDir(t)
	write(t, dir, "Dockerfile", "FROM php:8.3-fpm\n")

	result, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}

	php := techsNamed(result.Technologies, "PHP")
	if len(php) != 1 || php[0].Source != "Dockerfile" || php[0].Kernel != "" {
		t.Fatalf("expected only the Dockerfile line with no build, got %+v", php)
	}
}

func TestScan_HostPhpInstalled_ReportedAsAHostEntry(t *testing.T) {
	binary := filepath.Join(realTempDir(t), "php")
	writePhpBinary(t, binary, "8.4.27", 10)
	usePhpCandidates(t, binary)

	result, err := Scan(realTempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	php, ok := findTech(result.Technologies, "PHP")
	if !ok || php.Kernel != "8.4.27" || !IsHostSource(php.Source) {
		t.Fatalf("expected the installed PHP as a host entry, got %+v", result.Technologies)
	}
}

func TestScan_DistroPackagedPhp_ReachesTheResultWithItsPackageBuild(t *testing.T) {
	_, bin, info := fakeSystem(t)
	binary := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", binary)
	writePhpBinary(t, binary, "8.3.6", 10)
	usePhpCandidates(t, binary)

	result, err := Scan(realTempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	php, ok := findTech(result.Technologies, "PHP")
	if !ok || php.Kernel != "8.3.6-0ubuntu0.24.04.13" {
		t.Fatalf("expected Ubuntu's PHP with its package build, got %+v", result.Technologies)
	}
}

func TestScan_UnreadableDistroPackage_NoteReachesTheResult(t *testing.T) {
	_, bin, info := fakeSystem(t)
	binary := filepath.Join(bin, "php8.3")
	write(t, info, "php8.3-cli.list", binary+"\n")
	writePhpBinary(t, binary, "8.3.6", 10)
	usePhpCandidates(t, binary)

	result, err := Scan(realTempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Notes) != 1 || !strings.Contains(result.Notes[0], "Not listing PHP 8.3.6") {
		t.Fatalf("expected the skipped build noted, got %v", result.Notes)
	}
	if len(result.Uncertain) != 1 {
		t.Fatalf("expected PHP marked uncertain on the scan result, got %v", result.Uncertain)
	}
}

// A scheduled sweep never reads the shell profile that sets the PATH, so a PHP
// found only through it would come and go between an interactive scan and a sweep
func TestPhpCandidatePaths_PhpOnlyOnThePath_IsNotACandidate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps its PATH in the registry, which a scheduled task reads")
	}
	dir := realTempDir(t)
	writePhpBinary(t, filepath.Join(dir, "php"), "8.4.27", 10)
	t.Setenv("PATH", dir)
	t.Setenv("HOME", realTempDir(t))

	for _, path := range phpCandidatePaths() {
		if strings.HasPrefix(path, dir) {
			t.Fatalf("expected the PATH-only PHP left out, got %s", path)
		}
	}
}

func TestPhpCandidatePaths_VersionManagerInstall_IsACandidate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the version managers searched are Linux and macOS ones")
	}
	home := realTempDir(t)
	binary := filepath.Join(home, ".phpbrew", "php", "php-8.3.9", "bin", "php")
	writePhpBinary(t, binary, "8.3.9", 10)
	t.Setenv("HOME", home)

	for _, path := range phpCandidatePaths() {
		if path == binary {
			return
		}
	}
	t.Fatalf("expected %s among the candidates", binary)
}
