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

// ownByRpm answers the way rpm does for %{VERSION}-%{RELEASE}
func ownByRpm(versionRelease string) {
	rpmOwner = func(string) (string, rpmAnswer) { return versionRelease, rpmOwned }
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

// reportedBuild is the build sent for the one PHP row, empty when there is none
func reportedBuild(result *Result) string {
	php, _ := findTech(result.Technologies, "PHP")
	return php.Kernel
}

const (
	rockyRelease      = "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n"
	tumbleweedRelease = "ID=\"opensuse-tumbleweed\"\nID_LIKE=\"opensuse suse\"\n"
)

// The package build carries the revision the fixes land in, which is what the
// website reads to judge it by the distribution rather than php.net
func TestPhpHost_UbuntuPackage_ReportsThePackageBuild(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	result := hostPhp(t, path, "8.3.6")

	php, ok := findTech(result.Technologies, "PHP")
	if !ok || php.Version != "8.3" || php.Kernel != "8.3.6-0ubuntu0.24.04.13" {
		t.Fatalf("expected line 8.3 with Ubuntu's package build, got %+v", result.Technologies)
	}
}

func TestPhpHost_UbuntuPackage_IsMarkedPackaged(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	if php, _ := findTech(hostPhp(t, path, "8.3.6").Technologies, "PHP"); !php.DistroPackaged {
		t.Fatalf("expected the row marked as the distribution's, got %+v", php)
	}
}

func TestPhpHost_UpstreamInstall_IsNotMarkedPackaged(t *testing.T) {
	_, bin, _ := fakeSystem(t)

	if php, _ := findTech(hostPhp(t, filepath.Join(bin, "php"), "8.4.27").Technologies, "PHP"); php.DistroPackaged {
		t.Fatalf("expected an upstream row, got %+v", php)
	}
}

// dpkg writes its status file late, so a sweep during an upgrade can see a new
// binary against the old version, and the absence that causes proves nothing
func TestPhpHost_PackagedBuildUnreadable_MarksPhpUncertain(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.29-1~deb12u1", path)

	if result := hostPhp(t, path, "8.2.35"); len(result.Uncertain) != 1 || result.Uncertain[0] != "PHP" {
		t.Fatalf("expected PHP marked uncertain, got %v", result.Uncertain)
	}
}

func TestPhpHost_PackagedBuildRead_LeavesNothingUncertain(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.35-1~deb12u1", path)

	if result := hostPhp(t, path, "8.2.35"); len(result.Uncertain) != 0 {
		t.Fatalf("expected nothing uncertain, got %v", result.Uncertain)
	}
}

func TestPhpHost_UbuntuPackage_IsAHostEntry(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	php, _ := findTech(hostPhp(t, path, "8.3.6").Technologies, "PHP")

	if !IsHostSource(php.Source) {
		t.Fatalf("expected a host entry, so a project scan leaves it unticked, got %q", php.Source)
	}
}

func TestPhpHost_UbuntuPackage_LeavesNoNote(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", path)

	if result := hostPhp(t, path, "8.3.6"); len(result.Notes) != 0 {
		t.Fatalf("expected no note for a build that is listed, got %v", result.Notes)
	}
}

func TestPhpHost_DebianSecurityPackage_ReportsThePackageBuild(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.35-1~deb12u1", path)

	if build := reportedBuild(hostPhp(t, path, "8.2.35")); build != "8.2.35-1~deb12u1" {
		t.Fatalf("expected Debian's package build, got %q", build)
	}
}

func TestPhpHost_PackageVersionWithAnEpoch_DropsTheEpoch(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "1:8.3.6-0ubuntu0.24.04.13", path)

	if build := reportedBuild(hostPhp(t, path, "8.3.6")); build != "8.3.6-0ubuntu0.24.04.13" {
		t.Fatalf("expected the build without its epoch, got %q", build)
	}
}

// A package that disagrees with the binary it owns says nothing reliable about
// the build, and the binary's own version would be compared with php.net
func TestPhpHost_PackageVersionNotMatchingTheBinary_IsLeftOutWithANote(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.4-1ubuntu1", path)

	result := hostPhp(t, path, "8.3.6")

	if reported(result) {
		t.Fatalf("expected the build left out, got %+v", result.Technologies)
	}
	if len(result.Notes) != 1 || !strings.Contains(result.Notes[0], "PHP 8.3.6 ("+path+")") {
		t.Fatalf("expected a note naming the skipped build, got %v", result.Notes)
	}
}

func TestPhpHost_PackageVersionWithCharactersTheSiteRefuses_IsLeftOut(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu<b>", path)

	if result := hostPhp(t, path, "8.3.6"); reported(result) {
		t.Fatalf("expected the build left out, got %+v", result.Technologies)
	}
}

func TestPhpHost_UpstreamAndPackagedBuildsOfOneLine_ReportsTheUpstreamBuild(t *testing.T) {
	root, bin, info := fakeSystem(t)
	packagedPath := filepath.Join(bin, "php8.3")
	upstreamPath := filepath.Join(root, "usr", "local", "bin", "php8.3")
	makeDirs(t, root, "usr/local/bin")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", packagedPath)
	writePhpBinary(t, packagedPath, "8.3.6", 10)
	writePhpBinary(t, upstreamPath, "8.3.30", 10)

	result := &Result{}
	appendPhpHost(result, []string{packagedPath, upstreamPath})

	if len(result.Technologies) != 1 || result.Technologies[0].Kernel != "8.3.30" {
		t.Fatalf("expected one row carrying the build php.net can judge, got %+v", result.Technologies)
	}
}

func TestPhpHost_UpstreamAndPackagedBuildsOnTwoLines_ReportsBoth(t *testing.T) {
	root, bin, info := fakeSystem(t)
	packagedPath := filepath.Join(bin, "php8.3")
	upstreamPath := filepath.Join(root, "usr", "local", "bin", "php8.4")
	makeDirs(t, root, "usr/local/bin")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", packagedPath)
	writePhpBinary(t, packagedPath, "8.3.6", 10)
	writePhpBinary(t, upstreamPath, "8.4.27", 10)

	result := &Result{}
	appendPhpHost(result, []string{packagedPath, upstreamPath})

	if len(result.Technologies) != 2 {
		t.Fatalf("expected a row per line, got %+v", result.Technologies)
	}
}

func TestPhpHost_MultiarchListName_StillMatchesItsPackage(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php-fpm8.2")
	write(t, info, "php8.2-fpm:amd64.list", path+"\n")
	write(t, filepath.Dir(info), "status", "Package: php8.2-fpm\nVersion: 8.2.35-1+0~20261021.94+debian12~1.gbp8bff78\n")

	if build := reportedBuild(hostPhp(t, path, "8.2.35")); build != "8.2.35" {
		t.Fatalf("expected the version read through the multiarch list name, which marks it as Sury's, got %q", build)
	}
}

func TestPhpHost_SuryLaunchpadPpa_IsReported(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php8.2")
	ownByDpkg(t, info, "php8.2-cli", "8.2.34-1+ubuntu24.04.1+deb.sury.org+1", path)

	if build := reportedBuild(hostPhp(t, path, "8.2.34")); build != "8.2.34" {
		t.Fatalf("expected Sury's PHP reported with php.net's build, got %q", build)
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

		if build := reportedBuild(hostPhp(t, path, "8.3.36")); build != "8.3.36" {
			t.Errorf("%s: expected Sury's PHP reported with php.net's build, got %q", version, build)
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

func TestPhpHost_RedHatRebuildPackage_ReportsThePackageBuild(t *testing.T) {
	for _, osRelease := range []string{rockyRelease, "ID=\"ol\"\nID_LIKE=\"fedora\"\n", "ID=\"sles\"\n"} {
		root, bin, _ := fakeSystem(t)
		onSystem(t, root, osRelease)
		ownByRpm("8.0.30-1.el9_2")

		if build := reportedBuild(hostPhp(t, filepath.Join(bin, "php"), "8.0.30")); build != "8.0.30-1.el9_2" {
			t.Errorf("%q: expected the version and release, got %q", osRelease, build)
		}
	}
}

// A source build installed over the package keeps the package's ownership of the path
func TestPhpHost_RpmPackageNotMatchingTheBinary_IsLeftOutWithANote(t *testing.T) {
	root, bin, _ := fakeSystem(t)
	onSystem(t, root, rockyRelease)
	ownByRpm("8.3.14-1.el9_4")
	path := filepath.Join(bin, "php")

	result := hostPhp(t, path, "8.3.30")

	if reported(result) || len(result.Notes) != 1 {
		t.Fatalf("expected the build left out with a note, got %+v %v", result.Technologies, result.Notes)
	}
}

func TestPhpHost_RemiOnRedHat_IsReported(t *testing.T) {
	root, bin, _ := fakeSystem(t)
	onSystem(t, root, rockyRelease)
	ownByRpm("8.3.14-1.el9.remi")

	if build := reportedBuild(hostPhp(t, filepath.Join(bin, "php"), "8.3.14")); build != "8.3.14" {
		t.Fatalf("expected Remi's build reported as php.net's, got %q", build)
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

func TestPhpHost_SoftwareCollectionOnRedHat_ReportsThePackageBuild(t *testing.T) {
	root, _, _ := fakeSystem(t)
	onSystem(t, root, "ID=\"rhel\"\n")
	ownByRpm("7.3.20-1.el7")
	path := filepath.Join(root, "opt", "rh", "rh-php73", "root", "usr", "bin", "php")

	if build := reportedBuild(hostPhp(t, path, "7.3.20")); build != "7.3.20-1.el7" {
		t.Fatalf("expected Red Hat's collection with its package build, got %q", build)
	}
}

func TestPhpHost_RollingOrFedoraBasedRpmSystem_IsReported(t *testing.T) {
	for _, osRelease := range []string{tumbleweedRelease, "ID=\"amzn\"\nID_LIKE=\"fedora\"\n", "ID=fedora\n"} {
		root, bin, _ := fakeSystem(t)
		onSystem(t, root, osRelease)
		ownByRpm("8.4.13-1.1")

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
	ownByRpm("8.4.27-1.el9")

	if !reported(hostPhp(t, filepath.Join(bin, "php"), "8.4.27")) {
		t.Fatal("expected a source build on Debian reported")
	}
}

func TestPhpHost_UnknownSystemRpmPackage_FallsBackToTheReleaseTag(t *testing.T) {
	cases := map[string]string{
		"1.el9_4":                          "8.3.14-1.el9_4",
		"1.module+el8.10.0+21869+2b4b3e1a": "8.3.14-1.module+el8.10.0+21869+2b4b3e1a",
		"150600.3.12.1":                    "8.3.14-150600.3.12.1",
		"1.el9.remi":                       "8.3.14",
		"1.fc41":                           "8.3.14",
	}
	for release, want := range cases {
		_, bin, _ := fakeSystem(t)
		ownByRpm("8.3.14-" + release)

		if got := reportedBuild(hostPhp(t, filepath.Join(bin, "php"), "8.3.14")); got != want {
			t.Errorf("%s: reported %q, want %q", release, got, want)
		}
	}
}

func TestPhpHost_CliAndFpmOfOnePackage_GiveOneRow(t *testing.T) {
	_, bin, info := fakeSystem(t)
	cli := filepath.Join(bin, "php8.3")
	fpm := filepath.Join(bin, "php-fpm8.3")
	ownByDpkg(t, info, "php8.3-cli", "8.3.6-0ubuntu0.24.04.13", cli, fpm)
	writePhpBinary(t, cli, "8.3.6", 10)
	writePhpBinary(t, fpm, "8.3.6", 10)

	result := &Result{}
	appendPhpHost(result, []string{cli, fpm})

	if len(result.Technologies) != 1 {
		t.Fatalf("expected one row for one line, got %+v", result.Technologies)
	}
}

func TestPhpHost_CliAndFpmOfOneUnreadablePackage_GiveOneNote(t *testing.T) {
	_, bin, info := fakeSystem(t)
	cli := filepath.Join(bin, "php8.3")
	fpm := filepath.Join(bin, "php-fpm8.3")
	write(t, info, "php8.3-cli.list", cli+"\n"+fpm+"\n")
	writePhpBinary(t, cli, "8.3.6", 10)
	writePhpBinary(t, fpm, "8.3.6", 10)

	result := &Result{}
	appendPhpHost(result, []string{cli, fpm})

	if len(result.Notes) != 1 {
		t.Fatalf("expected one note for one line, got %v", result.Notes)
	}
}

func TestPhpHost_UnreadablePackageNote_DoesNotClaimSomethingElseTracksIt(t *testing.T) {
	_, bin, info := fakeSystem(t)
	path := filepath.Join(bin, "php")
	write(t, info, "php8.3-cli.list", path+"\n")

	result := hostPhp(t, path, "8.3.6")

	if len(result.Notes) != 1 || strings.Contains(result.Notes[0], "covers") {
		t.Fatalf("expected a note that promises no coverage, got %v", result.Notes)
	}
}
