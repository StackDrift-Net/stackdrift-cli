package detect

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePhpBinary stands in for a real build: the version marker sits in the
// middle of padding, NUL terminated, the way it sits in .rodata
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
	path := filepath.Join(t.TempDir(), "php")
	writePhpBinary(t, path, "8.3.14", 1000)

	if got := phpBinaryVersion(path); got != "8.3.14" {
		t.Fatalf("expected 8.3.14, got %q", got)
	}
}

func TestPhpBinaryVersion_MarkerSplitAcrossReads_StillRead(t *testing.T) {
	for _, offset := range []int{-20, -5, 0, 3} {
		path := filepath.Join(t.TempDir(), "php")
		writePhpBinary(t, path, "8.4.27", 1<<20+offset)

		if got := phpBinaryVersion(path); got != "8.4.27" {
			t.Fatalf("offset %d: expected 8.4.27, got %q", offset, got)
		}
	}
}

func TestPhpBinaryVersion_MarkerAtTheVeryEnd_StillRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php")
	content := append(bytes.Repeat([]byte{0x7f}, 1<<20-10), []byte("X-Powered-By: PHP/8.2.34")...)
	if err := os.WriteFile(path, content, 0o755); err != nil {
		t.Fatal(err)
	}

	if got := phpBinaryVersion(path); got != "8.2.34" {
		t.Fatalf("expected 8.2.34, got %q", got)
	}
}

func TestPhpBinaryVersion_DistroRevision_KeepsTheUpstreamRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php")
	writePhpBinary(t, path, "8.1.2-1ubuntu2.28", 10)

	if got := phpBinaryVersion(path); got != "8.1.2" {
		t.Fatalf("expected 8.1.2, got %q", got)
	}
}

func TestPhpBinaryVersion_ReleaseCandidate_KeepsTheSuffix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php")
	writePhpBinary(t, path, "8.6.0RC3", 10)

	if got := phpBinaryVersion(path); got != "8.6.0RC3" {
		t.Fatalf("expected 8.6.0RC3, got %q", got)
	}
}

func TestPhpBinaryVersion_NoMarker_ReportsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php")
	write(t, filepath.Dir(path), "php", "#!/bin/sh\nexec /usr/bin/php8.3 \"$@\"\n")

	if got := phpBinaryVersion(path); got != "" {
		t.Fatalf("expected nothing from a wrapper script, got %q", got)
	}
}

func TestPhpBinaryVersion_MarkerWithNoVersion_ReportsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php")
	writePhpBinary(t, path, "", 10)

	if got := phpBinaryVersion(path); got != "" {
		t.Fatalf("expected nothing, got %q", got)
	}
}

func TestPhpInstallVersion_WindowsLauncher_ReadsTheEngineDll(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "php.exe", "MZ launcher with no version in it")
	writePhpBinary(t, filepath.Join(dir, "php7ts.dll"), "7.4.33", 10)

	if got := phpInstallVersion(filepath.Join(dir, "php.exe")); got != "7.4.33" {
		t.Fatalf("expected 7.4.33 from the engine DLL, got %q", got)
	}
}

func TestPhpInstallVersion_ExtensionDllBeside_IsNotReadAsTheEngine(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "php.exe", "MZ launcher with no version in it")
	writePhpBinary(t, filepath.Join(dir, "php_xdebug.dll"), "7.4.33", 10)

	if got := phpInstallVersion(filepath.Join(dir, "php.exe")); got != "" {
		t.Fatalf("expected nothing, got %q", got)
	}
}

func TestPhpBinariesIn_PicksTheCliAndFpmBinariesOnly(t *testing.T) {
	dir := t.TempDir()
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
	path := filepath.Join(t.TempDir(), "php")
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
	dir := t.TempDir()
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
	dir := t.TempDir()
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
	dir := t.TempDir()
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
	appendPhpHost(result, []string{filepath.Join(t.TempDir(), "missing", "php")})

	if len(result.Technologies) != 0 || len(result.Notes) != 0 {
		t.Fatalf("expected nothing, got %+v %v", result.Technologies, result.Notes)
	}
}

func TestComparePhpBuilds_OrdersNumericallyWithPrereleasesBelow(t *testing.T) {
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
	dir := t.TempDir()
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
	dir := t.TempDir()
	write(t, dir, "composer.json", `{"require":{"php":"^8.2","laravel/framework":"^11.0"},"config":{"platform":{"php":"8.2.0"}}}`)

	result, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}

	if php, ok := findTech(result.Technologies, "PHP"); ok {
		t.Fatalf("expected no PHP from a version constraint, got %+v", php)
	}
}
