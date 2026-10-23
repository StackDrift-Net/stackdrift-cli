package detect

import (
	"path/filepath"
	"strings"
	"testing"
)

// fakeSystem stands up a bin directory the distribution check treats as the
// system's own, and a dpkg database with nothing in it yet
func fakeSystem(t *testing.T) (bin, info string) {
	t.Helper()
	root := t.TempDir()
	bin = filepath.Join(root, "usr", "bin")
	info = filepath.Join(root, "dpkg", "info")
	makeDirs(t, root, "usr/bin", "dpkg/info")

	dirs, infoDir, status, rpm := distroBinDirs, dpkgInfoDir, dpkgStatusPath, rpmRelease
	t.Cleanup(func() { distroBinDirs, dpkgInfoDir, dpkgStatusPath, rpmRelease = dirs, infoDir, status, rpm })
	distroBinDirs = []string{bin}
	dpkgInfoDir = info
	dpkgStatusPath = filepath.Join(root, "dpkg", "status")
	return bin, info
}

func ownByDpkg(t *testing.T, info, pkg, version string, paths ...string) {
	t.Helper()
	write(t, info, pkg+".list", "/.\n/usr\n"+strings.Join(paths, "\n")+"\n")
	write(t, filepath.Dir(info), "status",
		"Package: libc6\nStatus: install ok installed\nVersion: 2.39-0ubuntu8\n\n"+
			"Package: "+pkg+"\nStatus: install ok installed\nVersion: "+version+"\nDescription: x\n")
}

func ownByRpm(t *testing.T, release string) {
	t.Helper()
	rpmRelease = func(string) (string, bool) { return release, true }
}

func hostPhp(t *testing.T, path, version string) *Result {
	t.Helper()
	writePhpBinary(t, path, version, 10)
	result := &Result{}
	appendPhpHost(result, []string{path})
	return result
}

func TestPhpHost_UbuntuPackage_IsLeftOutWithANote(t *testing.T) {
	bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	result := hostPhp(t, path, "8.3.6")

	if _, ok := findTech(result.Technologies, "PHP"); ok {
		t.Fatalf("expected Ubuntu's PHP left out, got %+v", result.Technologies)
	}
	if len(result.Notes) != 1 || !strings.Contains(result.Notes[0], "PHP 8.3.6 ("+path+")") {
		t.Fatalf("expected a note naming the skipped build, got %v", result.Notes)
	}
}

func TestPhpHost_DebianSecurityPackage_IsLeftOut(t *testing.T) {
	bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.35-1~deb12u1", path)

	if result := hostPhp(t, path, "8.2.35"); len(result.Technologies) != 0 {
		t.Fatalf("expected Debian's PHP left out, got %+v", result.Technologies)
	}
}

func TestPhpHost_MultiarchListName_StillMatchesItsPackage(t *testing.T) {
	bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php-fpm8.2")
	write(t, info, "php8.2-fpm:amd64.list", path+"\n")
	write(t, filepath.Dir(info), "status", "Package: php8.2-fpm\nVersion: 8.2.35-1+0~20261021.94+debian12~1.gbp8bff78\n")

	if _, ok := findTech(hostPhp(t, path, "8.2.35").Technologies, "PHP"); !ok {
		t.Fatal("expected the version read through the multiarch list name, which marks it as Sury's")
	}
}

func TestPhpHost_SuryLaunchpadPpa_IsReported(t *testing.T) {
	bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.34-1+ubuntu24.04.1+deb.sury.org+1", path)

	if _, ok := findTech(hostPhp(t, path, "8.2.34").Technologies, "PHP"); !ok {
		t.Fatal("expected Sury's PHP reported")
	}
}

func TestPhpHost_SuryRepository_IsReported(t *testing.T) {
	for _, version := range []string{
		"8.3.36-1+0~20261021.88+debian12~1.gbp250f7c",
		"8.4.27-1+0~20261021.57+ubuntu24.04~1.gbp7636b9",
		"1:7.4.33-31+0~20261021.121+debian12~1.gbpe9c428",
	} {
		bin, info := fakeSystem(t)
		path := filepath.Join(bin, "php")
		ownByDpkg(t, info, "php-cli", version, path)

		if _, ok := findTech(hostPhp(t, path, "8.3.36").Technologies, "PHP"); !ok {
			t.Errorf("%s: expected Sury's PHP reported", version)
		}
	}
}

func TestPhpHost_DpkgOwnedButUnreadableVersion_IsLeftOut(t *testing.T) {
	bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	write(t, info, "php8.3-cli.list", path+"\n")

	if result := hostPhp(t, path, "8.3.6"); len(result.Technologies) != 0 {
		t.Fatalf("expected an owned build with no readable version left out, got %+v", result.Technologies)
	}
}

// cPanel's builds are rpm packages too, but they track php.net
func TestPhpHost_PackageOutsideTheSystemBinDirs_IsReported(t *testing.T) {
	fakeSystem(t)
	ownByRpm(t, "1.1.1.cpanel")
	path := filepath.Join(t.TempDir(), "opt", "cpanel", "ea-php82", "root", "usr", "bin", "php")

	if _, ok := findTech(hostPhp(t, path, "8.2.27").Technologies, "PHP"); !ok {
		t.Fatal("expected a control panel build reported")
	}
}

func TestPhpHost_DpkgPackageOutsideTheSystemBinDirs_IsReported(t *testing.T) {
	_, info := fakeSystem(t)
	path := filepath.Join(t.TempDir(), "opt", "php", "8.2", "bin", "php")
	ownByDpkg(t, info, "php8.2-custom", "8.2.27-1", path)

	if _, ok := findTech(hostPhp(t, path, "8.2.27").Technologies, "PHP"); !ok {
		t.Fatal("expected a build outside the system directories reported")
	}
}

func TestPhpHost_NoPackageOwnsIt_IsReported(t *testing.T) {
	bin, info := fakeSystem(t)
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", filepath.Join(bin, "php8.3"))
	rpmRelease = func(string) (string, bool) { return "", false }

	if _, ok := findTech(hostPhp(t, filepath.Join(bin, "php"), "8.4.27").Technologies, "PHP"); !ok {
		t.Fatal("expected a build no package owns reported")
	}
}

func TestPhpHost_RedHatPackage_IsLeftOut(t *testing.T) {
	for _, release := range []string{"1.el9_4", "1.module+el8.10.0+21869+2b4b3e1a", "150600.3.12.1"} {
		bin, _ := fakeSystem(t)
		ownByRpm(t, release)

		if result := hostPhp(t, filepath.Join(bin, "php"), "8.0.30"); len(result.Technologies) != 0 {
			t.Errorf("%s: expected the distribution's PHP left out, got %+v", release, result.Technologies)
		}
	}
}

func TestPhpHost_RemiOrFedoraPackage_IsReported(t *testing.T) {
	for _, release := range []string{"1.el9.remi", "1.fc41"} {
		bin, _ := fakeSystem(t)
		ownByRpm(t, release)

		if _, ok := findTech(hostPhp(t, filepath.Join(bin, "php"), "8.3.14").Technologies, "PHP"); !ok {
			t.Errorf("%s: expected an upstream build reported", release)
		}
	}
}

func TestPhpHost_CliAndFpmOfOnePackage_GiveOneNote(t *testing.T) {
	bin, info := fakeSystem(t)
	cli := filepath.Join(bin, "php8.3")
	fpm := filepath.Join(bin, "php-fpm8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", cli, fpm)
	writePhpBinary(t, cli, "8.3.6", 10)
	writePhpBinary(t, fpm, "8.3.6", 10)

	result := &Result{}
	appendPhpHost(result, []string{cli, fpm})

	if len(result.Notes) != 1 {
		t.Fatalf("expected one note for one line, got %v", result.Notes)
	}
}
