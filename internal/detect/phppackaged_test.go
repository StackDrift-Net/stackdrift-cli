package detect

import (
	"path/filepath"
	"strings"
	"testing"
)

// fakeSystem stands up a bin directory the distribution check treats as the
// system's own, an empty dpkg database, no os-release and an rpm that owns
// nothing. The root is returned resolved, since the check compares resolved
// paths and a temp dir can sit behind a link
func fakeSystem(t *testing.T) (root, bin, info string) {
	t.Helper()
	root = realTempDir(t)
	bin = filepath.Join(root, "usr", "bin")
	info = filepath.Join(root, "dpkg", "info")
	makeDirs(t, root, "usr/bin", "dpkg/info")

	dirs, infoDir, status, osRelease, rpm := distroBinDirs, dpkgInfoDir, dpkgStatusPath, hostOsReleasePath, rpmOwner
	t.Cleanup(func() {
		distroBinDirs, dpkgInfoDir, dpkgStatusPath, hostOsReleasePath, rpmOwner = dirs, infoDir, status, osRelease, rpm
	})
	distroBinDirs = []string{bin, filepath.Join(root, "opt", "rh", "*", "root", "usr", "bin")}
	dpkgInfoDir = info
	dpkgStatusPath = filepath.Join(root, "dpkg", "status")
	hostOsReleasePath = filepath.Join(root, "os-release")
	rpmOwner = func(string) (string, rpmAnswer) { return "", rpmNotOwned }
	return root, bin, info
}

func onSystem(t *testing.T, root, osRelease string) {
	t.Helper()
	write(t, root, "os-release", osRelease)
}

func ownByDpkg(t *testing.T, info, pkg, version string, paths ...string) {
	t.Helper()
	write(t, info, pkg+".list", "/.\n/usr\n"+strings.Join(paths, "\n")+"\n")
	write(t, filepath.Dir(info), "status",
		"Package: libc6\nStatus: install ok installed\nVersion: 2.39-0ubuntu8\n\n"+
			"Package: "+pkg+"\nStatus: install ok installed\nVersion: "+version+"\nDescription: x\n")
}

func ownByRpm(release string) {
	rpmOwner = func(string) (string, rpmAnswer) { return release, rpmOwned }
}

func hostPhp(t *testing.T, path, version string) *Result {
	t.Helper()
	writePhpBinary(t, path, version, 10)
	result := &Result{}
	appendPhpHost(result, []string{path})
	return result
}

func reported(result *Result) bool {
	_, ok := findTech(result.Technologies, "PHP")
	return ok
}

const (
	rockyRelease      = "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n"
	tumbleweedRelease = "ID=\"opensuse-tumbleweed\"\nID_LIKE=\"opensuse suse\"\n"
)

func TestPhpHost_UbuntuPackage_IsLeftOutWithANote(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	result := hostPhp(t, path, "8.3.6")

	if reported(result) {
		t.Fatalf("expected Ubuntu's PHP left out, got %+v", result.Technologies)
	}
	if len(result.Notes) != 1 || !strings.Contains(result.Notes[0], "PHP 8.3.6 ("+path+")") {
		t.Fatalf("expected a note naming the skipped build, got %v", result.Notes)
	}
}

func TestPhpHost_DebianSecurityPackage_IsLeftOut(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.35-1~deb12u1", path)

	if result := hostPhp(t, path, "8.2.35"); reported(result) {
		t.Fatalf("expected Debian's PHP left out, got %+v", result.Technologies)
	}
}

func TestPhpHost_MultiarchListName_StillMatchesItsPackage(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php-fpm8.2")
	write(t, info, "php8.2-fpm:amd64.list", path+"\n")
	write(t, filepath.Dir(info), "status", "Package: php8.2-fpm\nVersion: 8.2.35-1+0~20261021.94+debian12~1.gbp8bff78\n")

	if !reported(hostPhp(t, path, "8.2.35")) {
		t.Fatal("expected the version read through the multiarch list name, which marks it as Sury's")
	}
}

func TestPhpHost_SuryLaunchpadPpa_IsReported(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.34-1+ubuntu24.04.1+deb.sury.org+1", path)

	if !reported(hostPhp(t, path, "8.2.34")) {
		t.Fatal("expected Sury's PHP reported")
	}
}

func TestPhpHost_SuryRepository_IsReported(t *testing.T) {
	for _, version := range []string{
		"8.3.36-1+0~20261021.88+debian12~1.gbp250f7c",
		"8.4.27-1+0~20261021.57+ubuntu24.04~1.gbp7636b9",
		"1:7.4.33-31+0~20261021.121+debian12~1.gbpe9c428",
	} {
		_, bin, info := fakeSystem(t)
		path := filepath.Join(bin, "php")
		ownByDpkg(t, info, "php-cli", version, path)

		if !reported(hostPhp(t, path, "8.3.36")) {
			t.Errorf("%s: expected Sury's PHP reported", version)
		}
	}
}

func TestPhpHost_DpkgOwnedButUnreadableVersion_IsLeftOut(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	write(t, info, "php8.3-cli.list", path+"\n")

	if result := hostPhp(t, path, "8.3.6"); reported(result) {
		t.Fatalf("expected an owned build with no readable version left out, got %+v", result.Technologies)
	}
}

// cPanel's builds are rpm packages too, but they track php.net
func TestPhpHost_RpmPackageOutsideTheSystemBinDirs_IsReported(t *testing.T) {
	root, _, _ := fakeSystem(t)
	onSystem(t, root, rockyRelease)
	ownByRpm("1.1.1.cpanel")
	path := filepath.Join(root, "opt", "cpanel", "ea-php82", "root", "usr", "bin", "php")

	if !reported(hostPhp(t, path, "8.2.27")) {
		t.Fatal("expected a control panel build reported")
	}
}

func TestPhpHost_DpkgPackageOutsideTheSystemBinDirs_IsReported(t *testing.T) {
	root, _, info := fakeSystem(t)
	path := filepath.Join(root, "opt", "php", "8.2", "bin", "php")
	ownByDpkg(t, info, "php8.2-custom", "8.2.27-1", path)

	if !reported(hostPhp(t, path, "8.2.27")) {
		t.Fatal("expected a build outside the system directories reported")
	}
}

func TestPhpHost_NoPackageOwnsIt_IsReported(t *testing.T) {
	_, bin, info := fakeSystem(t)
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", filepath.Join(bin, "php8.3"))

	if !reported(hostPhp(t, filepath.Join(bin, "php"), "8.4.27")) {
		t.Fatal("expected a build no package owns reported")
	}
}

func TestPhpHost_RedHatRebuildPackage_IsLeftOut(t *testing.T) {
	for _, osRelease := range []string{rockyRelease, "ID=\"ol\"\nID_LIKE=\"fedora\"\n", "ID=\"sles\"\n"} {
		root, bin, _ := fakeSystem(t)
		onSystem(t, root, osRelease)
		ownByRpm("1.el9_2")

		if result := hostPhp(t, filepath.Join(bin, "php"), "8.0.30"); reported(result) {
			t.Errorf("%q: expected the distribution's PHP left out, got %+v", osRelease, result.Technologies)
		}
	}
}

func TestPhpHost_RemiOnRedHat_IsReported(t *testing.T) {
	root, bin, _ := fakeSystem(t)
	onSystem(t, root, rockyRelease)
	ownByRpm("1.el9.remi")

	if !reported(hostPhp(t, filepath.Join(bin, "php"), "8.3.14")) {
		t.Fatal("expected Remi's build reported")
	}
}

func TestPhpHost_RpmCannotAnswerOnRedHat_IsLeftOut(t *testing.T) {
	root, bin, _ := fakeSystem(t)
	onSystem(t, root, rockyRelease)
	rpmOwner = func(string) (string, rpmAnswer) { return "", rpmUnknown }

	if result := hostPhp(t, filepath.Join(bin, "php"), "8.2.13"); reported(result) {
		t.Fatalf("expected a build rpm could not vouch for left out, got %+v", result.Technologies)
	}
}

func TestPhpHost_SoftwareCollectionOnRedHat_IsLeftOut(t *testing.T) {
	root, _, _ := fakeSystem(t)
	onSystem(t, root, "ID=\"rhel\"\n")
	ownByRpm("1.el7")
	path := filepath.Join(root, "opt", "rh", "rh-php73", "root", "usr", "bin", "php")

	if result := hostPhp(t, path, "7.3.20"); reported(result) {
		t.Fatalf("expected Red Hat's collection left out, got %+v", result.Technologies)
	}
}

func TestPhpHost_RollingOrFedoraBasedRpmSystem_IsReported(t *testing.T) {
	for _, osRelease := range []string{tumbleweedRelease, "ID=\"amzn\"\nID_LIKE=\"fedora\"\n", "ID=fedora\n"} {
		root, bin, _ := fakeSystem(t)
		onSystem(t, root, osRelease)
		ownByRpm("1.1")

		if !reported(hostPhp(t, filepath.Join(bin, "php8"), "8.4.13")) {
			t.Errorf("%q: expected a build that follows php.net reported", osRelease)
		}
	}
}

// A system binary on Debian that dpkg does not own was built there, whatever an
// rpm installed beside dpkg might claim
func TestPhpHost_DebianSystemNotOwnedByDpkg_IsReportedWithoutAskingRpm(t *testing.T) {
	root, bin, _ := fakeSystem(t)
	onSystem(t, root, "ID=debian\n")
	ownByRpm("1.el9")

	if !reported(hostPhp(t, filepath.Join(bin, "php"), "8.4.27")) {
		t.Fatal("expected a source build on Debian reported")
	}
}

func TestPhpHost_UnknownSystemRpmPackage_FallsBackToTheReleaseTag(t *testing.T) {
	cases := map[string]bool{"1.el9_4": false, "1.module+el8.10.0+21869+2b4b3e1a": false, "150600.3.12.1": false, "1.el9.remi": true, "1.fc41": true}
	for release, want := range cases {
		_, bin, _ := fakeSystem(t)
		ownByRpm(release)

		if got := reported(hostPhp(t, filepath.Join(bin, "php"), "8.3.14")); got != want {
			t.Errorf("%s: reported %v, want %v", release, got, want)
		}
	}
}

func TestPhpHost_CliAndFpmOfOnePackage_GiveOneNote(t *testing.T) {
	_, bin, info := fakeSystem(t)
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

func TestPhpHost_PackagedNote_DoesNotClaimSomethingElseTracksIt(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	result := hostPhp(t, path, "8.3.6")

	if len(result.Notes) != 1 || strings.Contains(result.Notes[0], "covers") {
		t.Fatalf("expected a note that promises no coverage, got %v", result.Notes)
	}
}
