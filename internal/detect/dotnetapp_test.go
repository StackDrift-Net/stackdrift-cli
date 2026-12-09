package detect

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const selfContainedConfig = `{
  "runtimeOptions": {
    "tfm": "net9.0",
    "includedFrameworks": [
      { "name": "Microsoft.NETCore.App", "version": "%s" },
      { "name": "Microsoft.AspNetCore.App", "version": "%s" }
    ]
  }
}`

// writeSelfContainedApp lays out what dotnet publish --self-contained leaves in
// the app folder that matters here, the runtime config and the native runtime
func writeSelfContainedApp(t *testing.T, dir, version, native string) string {
	t.Helper()
	config := filepath.Join(dir, "Nop.Web.runtimeconfig.json")
	write(t, dir, "Nop.Web.runtimeconfig.json", fmt.Sprintf(selfContainedConfig, version, version))
	if native != "" {
		write(t, dir, native, "\x7fELF")
	}
	return config
}

func runtimes(result *Result) []Technology {
	return techsNamed(result.Technologies, ".NET Core Runtime")
}

func TestScanTree_SelfContainedApp_ReportsTheBundledRuntime(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(root, "nopCommerce"), "9.0.8", "libcoreclr.so")

	result := &Result{}
	if err := scanTree(root, result); err != nil {
		t.Fatal(err)
	}

	got := runtimes(result)
	if len(got) != 1 || got[0].Version != "9.0" || got[0].Kernel != "9.0.8" {
		t.Fatalf("expected line 9.0 on build 9.0.8, got %+v", got)
	}
}

func TestScanTree_SelfContainedApp_IsAProjectEntryMarkedBundled(t *testing.T) {
	root := realTempDir(t)
	config := writeSelfContainedApp(t, filepath.Join(root, "app"), "9.0.8", "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	got := runtimes(result)
	if len(got) != 1 || IsHostSource(got[0].Source) || got[0].Source != config || !got[0].Bundled {
		t.Fatalf("expected a ticked, bundled entry naming its config, got %+v", got)
	}
}

// Windows publishes coreclr.dll beside the app instead
func TestScanTree_SelfContainedWindowsApp_ReportsTheBundledRuntime(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, root, "8.0.11", "coreclr.dll")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 1 || got[0].Kernel != "8.0.11" {
		t.Fatalf("expected the Windows bundle read, got %+v", got)
	}
}

// A framework dependent app runs on the shared install, which is found on its own
func TestScanTree_FrameworkDependentApp_ReportsNothing(t *testing.T) {
	root := realTempDir(t)
	write(t, root, "App.runtimeconfig.json",
		`{"runtimeOptions":{"tfm":"net8.0","framework":{"name":"Microsoft.NETCore.App","version":"8.0.0"}}}`)
	write(t, root, "libcoreclr.so", "x")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 0 || len(result.Uncertain) != 0 {
		t.Fatalf("expected nothing reported and nothing uncertain, got %+v %v", got, result.Uncertain)
	}
}

// A backup that copied only the json files is not an app, and must not freeze anything
func TestScanTree_SelfContainedConfigWithNoNativeRuntime_ReportsNothing(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, root, "9.0.8", "")

	result := &Result{}
	_ = scanTree(root, result)

	if len(runtimes(result)) != 0 || len(result.Uncertain) != 0 || len(result.Notes) != 0 {
		t.Fatalf("expected nothing at all, got %+v %v %v", runtimes(result), result.Uncertain, result.Notes)
	}
}

// An app that is plainly there but cannot be read is said out loud rather than dropped quietly
func TestScanTree_UnreadableConfigBesideANativeRuntime_LeavesANote(t *testing.T) {
	root := realTempDir(t)
	write(t, root, "App.runtimeconfig.json", `{"runtimeOptions":{"includedFrameworks":[`)
	write(t, root, "libcoreclr.so", "x")

	result := &Result{}
	_ = scanTree(root, result)

	if len(result.Notes) != 1 || len(result.Uncertain) != 0 {
		t.Fatalf("expected one note and nothing uncertain, got %v %v", result.Notes, result.Uncertain)
	}
}

func TestScanTree_UnreadableConfigWithNoNativeRuntime_LeavesNoNote(t *testing.T) {
	root := realTempDir(t)
	write(t, root, "App.runtimeconfig.json", `{"runtimeOptions":{"includedFrameworks":[`)

	result := &Result{}
	_ = scanTree(root, result)

	if len(result.Notes) != 0 {
		t.Fatalf("expected no note for a file that is not an app, got %v", result.Notes)
	}
}

func TestScanTree_ConfigWithAByteOrderMark_ReportsTheBundledRuntime(t *testing.T) {
	root := realTempDir(t)
	write(t, root, "App.runtimeconfig.json", "\ufeff"+fmt.Sprintf(selfContainedConfig, "9.0.8", "9.0.8"))
	write(t, root, "libcoreclr.so", "x")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 1 || got[0].Kernel != "9.0.8" {
		t.Fatalf("expected the byte order mark skipped, got %+v %v", got, result.Notes)
	}
}

func TestScanTree_BundledVersionThatIsNotAVersion_ReportsNothingAndLeavesNoNote(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, root, "latest", "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 0 || len(result.Notes) != 0 {
		t.Fatalf("expected nothing reported, got %+v %v", got, result.Notes)
	}
}

// The website refuses a build past its column, and a refused build aborts the whole sweep
func TestScanTree_BundledVersionLongerThanTheSiteAccepts_ReportsNothing(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, root, "9.0.0-"+strings.Repeat("a", 100), "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 0 {
		t.Fatalf("expected an overlong build left out, got %+v", got)
	}
}

// Capistrano and Deployer keep old releases beside the one current points at
func TestScanTree_SupersededRelease_IsSkipped(t *testing.T) {
	root := realTempDir(t)
	site := filepath.Join(root, "shop")
	writeSelfContainedApp(t, filepath.Join(site, "releases", "20260101"), "9.0.1", "libcoreclr.so")
	writeSelfContainedApp(t, filepath.Join(site, "releases", "20261201"), "9.0.11", "libcoreclr.so")
	if err := os.Symlink(filepath.Join(site, "releases", "20261201"), filepath.Join(site, "current")); err != nil {
		t.Fatal(err)
	}

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 1 || got[0].Kernel != "9.0.11" {
		t.Fatalf("expected only the current release, got %+v", got)
	}
}

func TestScanTree_ReleasesWithNoCurrentLink_AreAllRead(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(root, "releases", "a"), "9.0.1", "libcoreclr.so")
	writeSelfContainedApp(t, filepath.Join(root, "releases", "b"), "9.0.11", "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 1 || got[0].Kernel != "9.0.1" {
		t.Fatalf("expected the older release when none is marked current, got %+v", got)
	}
}

// Build output in a repository is not what any machine runs
func TestScanTree_SelfContainedAppUnderBin_IsNotReported(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(root, "bin", "Release", "net9.0", "linux-x64"), "9.0.8", "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 0 {
		t.Fatalf("expected build output skipped, got %+v", got)
	}
}

// Copies never roll forward onto each other, so the older one is what the line is exposed to
func TestScanTree_TwoAppsOnOneLine_ReportsTheOlderBuildAndItsApp(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(root, "a"), "9.0.20", "libcoreclr.so")
	older := writeSelfContainedApp(t, filepath.Join(root, "b"), "9.0.8", "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 1 || got[0].Kernel != "9.0.8" || got[0].Source != older {
		t.Fatalf("expected one row on the older build naming its app, got %+v", got)
	}
}

func TestAddBundledRuntime_ImageRowOnTheSameLine_IsLeftAlone(t *testing.T) {
	result := &Result{Technologies: []Technology{{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.20", Source: "Dockerfile"}}}

	addBundledRuntime(result, "9.0.8", "/srv/app/App.runtimeconfig.json")

	if len(result.Technologies) != 2 || result.Technologies[0].Kernel != "9.0.20" {
		t.Fatalf("expected the image row untouched and a row of its own, got %+v", result.Technologies)
	}
}

func TestScanTree_TwoAppsOnTwoLines_ReportsBoth(t *testing.T) {
	root := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(root, "a"), "8.0.11", "libcoreclr.so")
	writeSelfContainedApp(t, filepath.Join(root, "b"), "9.0.8", "libcoreclr.so")

	result := &Result{}
	_ = scanTree(root, result)

	if got := runtimes(result); len(got) != 2 {
		t.Fatalf("expected a row per line, got %+v", got)
	}
}

// The case that started this, a store deployed to /var/www and a scan run from /root
func TestWebRoot_SelfContainedApp_IsAHostEntryMarkedBundled(t *testing.T) {
	server := realTempDir(t)
	config := writeSelfContainedApp(t, filepath.Join(server, "www", "nopCommerce"), "9.0.8", "libcoreclr.so")

	result := &Result{}
	searchWebRoot(result, server)

	got := runtimes(result)
	if len(got) != 1 || got[0].Kernel != "9.0.8" || got[0].Source != SourceHostPrefix+config || !got[0].Bundled {
		t.Fatalf("expected an unticked bundled entry naming its config, got %+v", got)
	}
}

func TestScan_UnreadableWebRootConfig_NoteReachesTheResult(t *testing.T) {
	server := realTempDir(t)
	write(t, filepath.Join(server, "www", "app"), "App.runtimeconfig.json", "{")
	write(t, filepath.Join(server, "www", "app"), "libcoreclr.so", "x")
	useSearchRoots(t, server)

	result, err := Scan(realTempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Notes) != 1 {
		t.Fatalf("expected the note on the scan result, got %v", result.Notes)
	}
}

func TestScan_UnreadableConfigInTheScannedDirectory_NoteReachesTheResult(t *testing.T) {
	root := realTempDir(t)
	write(t, root, "App.runtimeconfig.json", "{")
	write(t, root, "libcoreclr.so", "x")

	result, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Notes) != 1 {
		t.Fatalf("expected the note on the scan result, got %v", result.Notes)
	}
}

// A store deployed with dotnet publish -o publish lands in a folder a repository walk skips
func TestWebRoot_AppInAPublishOrBinFolder_IsFound(t *testing.T) {
	for _, folder := range []string{"publish", "bin", "dist", "build"} {
		server := realTempDir(t)
		writeSelfContainedApp(t, filepath.Join(server, "www", "shop", folder), "9.0.8", "libcoreclr.so")

		result := &Result{}
		searchWebRoot(result, server)

		if got := runtimes(result); len(got) != 1 {
			t.Errorf("%s: expected the deployed app found, got %+v", folder, got)
		}
	}
}

func TestScan_WebRootApp_ReachesTheResult(t *testing.T) {
	server := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(server, "www", "app"), "42.0.3", "libcoreclr.so")
	useSearchRoots(t, server)

	result, err := Scan(realTempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	for _, runtime := range runtimes(result) {
		if runtime.Version == "42.0" && runtime.Kernel == "42.0.3" && runtime.Bundled {
			return
		}
	}
	t.Fatalf("expected the bundled runtime on the scan result, got %+v", runtimes(result))
}

func TestAlignMachineRuntimes_AppOlderThanSharedInstall_ReportsTheAppBuild(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: SourceHostPrefix + "/var/www/app/App.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.23", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	got := dedupeTechnologies(alignMachineRuntimes(techs))

	if len(got) != 1 || got[0].Kernel != "9.0.8" {
		t.Fatalf("expected the older bundled build, got %+v", got)
	}
}

func TestAlignMachineRuntimes_SharedInstallOlderThanApp_ReportsTheSharedBuild(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.23", Source: SourceHostPrefix + "/var/www/app/App.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.5", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	got := dedupeTechnologies(alignMachineRuntimes(techs))

	if len(got) != 1 || got[0].Kernel != "9.0.5" {
		t.Fatalf("expected the older shared build, got %+v", got)
	}
}

// One row per line survives, so the app in the scanned directory carries the
// machine's oldest copy rather than hiding an older shared install
func TestAlignMachineRuntimes_ProjectApp_TakesTheMachinesOldestBuild(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.20", Source: "/srv/app/App.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.5", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	got := alignMachineRuntimes(techs)

	if got[0].Kernel != "9.0.5" || IsHostSource(got[0].Source) {
		t.Fatalf("expected the older build on a row that stays a project row, got %+v", got[0])
	}
}

// An image is an install of its own
func TestAlignMachineRuntimes_ImageRow_KeepsItsOwnBuild(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.11", Source: "Dockerfile"},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.5", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	if got := alignMachineRuntimes(techs); got[0].Kernel != "9.0.11" {
		t.Fatalf("expected the image build untouched, got %+v", got[0])
	}
}

// A shared install on the line is something the watcher may move, so the
// merged row must not carry the bundled marker that stops it
func TestAlignMachineRuntimes_AppAndSharedInstallOnOneLine_IsNotBundled(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.11", Source: SourceHostPrefix + "/opt/microsoft/powershell/7/pwsh.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.23", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	if got := dedupeTechnologies(alignMachineRuntimes(techs)); len(got) != 1 || got[0].Bundled {
		t.Fatalf("expected one row that is not bundled, got %+v", got)
	}
}

func TestAlignMachineRuntimes_TwoAppsOnOneLine_StayBundled(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.11", Source: SourceHostPrefix + "/opt/a/a.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: SourceHostPrefix + "/var/www/b/b.runtimeconfig.json", Bundled: true},
	}

	if got := dedupeTechnologies(alignMachineRuntimes(techs)); len(got) != 1 || !got[0].Bundled {
		t.Fatalf("expected one bundled row, got %+v", got)
	}
}

// The hint has to name the install whose build the row reports
func TestAlignMachineRuntimes_MachineRow_NamesTheOldestCopy(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.11", Source: SourceHostPrefix + "/opt/microsoft/powershell/7/pwsh.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.5", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	got := dedupeTechnologies(alignMachineRuntimes(techs))

	if len(got) != 1 || got[0].Source != SourceHostPrefix+"/usr/share/dotnet" {
		t.Fatalf("expected the row to name the shared install, got %+v", got)
	}
}

func TestAlignMachineRuntimes_RowWithNoBuild_DoesNotSetTheLine(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Source: SourceHostPrefix + "/usr/share/dotnet"},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: SourceHostPrefix + "/var/www/app/App.runtimeconfig.json", Bundled: true},
	}

	if got := alignMachineRuntimes(techs); got[0].Kernel != "9.0.8" || got[1].Kernel != "9.0.8" {
		t.Fatalf("expected the known build on both, got %+v", got)
	}
}

func TestAlignMachineRuntimes_RowWithNoBuildAfterOne_KeepsTheKnownBuild(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: SourceHostPrefix + "/var/www/app/App.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Source: SourceHostPrefix + "/usr/share/dotnet"},
	}

	if got := alignMachineRuntimes(techs); got[0].Kernel != "9.0.8" || got[1].Kernel != "9.0.8" {
		t.Fatalf("expected a missing build never to win, got %+v", got)
	}
}

// The watcher merges every path of a project and settles it through Dedupe
func TestDedupe_TwoPathsWithAppsOnOneLine_KeepsTheOlderBuild(t *testing.T) {
	result := &Result{Technologies: []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.20", Source: "/srv/a/a.runtimeconfig.json", Bundled: true},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: "/srv/b/b.runtimeconfig.json", Bundled: true},
	}}

	Dedupe(result)

	if len(result.Technologies) != 1 || result.Technologies[0].Kernel != "9.0.8" {
		t.Fatalf("expected the older build across paths, got %+v", result.Technologies)
	}
}

// An image is an install of its own, whichever order the walk met them in
func TestDedupe_ImageBeforeAnAppOnOneLine_KeepsTheImageWithoutABuild(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core Runtime", Version: "9.0", Category: "Framework", Source: "Dockerfile"},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: "/srv/app/App.runtimeconfig.json", Bundled: true},
	}

	if got := dedupeTechnologies(techs); got[0].Kernel != "" {
		t.Fatalf("expected the image row to keep no build, got %+v", got[0])
	}
}

func TestAlignMachineRuntimes_SdkRows_AreUntouched(t *testing.T) {
	techs := []Technology{
		{Name: ".NET Core SDK", Version: "9.0", Kernel: "9.0.308", Source: SourceHostPrefix + "/usr/share/dotnet"},
		{Name: ".NET Core Runtime", Version: "9.0", Kernel: "9.0.8", Source: SourceHostPrefix + "/var/www/app/App.runtimeconfig.json", Bundled: true},
	}

	if got := alignMachineRuntimes(techs); got[0].Kernel != "9.0.308" {
		t.Fatalf("expected the SDK build untouched, got %+v", got)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestScan_SharedInstallOlderThanAWebRootApp_ReportsTheSharedBuild(t *testing.T) {
	server := realTempDir(t)
	writeSelfContainedApp(t, filepath.Join(server, "www", "app"), "42.0.3", "libcoreclr.so")
	useSearchRoots(t, server)
	shared := realTempDir(t)
	makeDirs(t, shared, "shared/Microsoft.NETCore.App/42.0.1")
	t.Setenv("DOTNET_ROOT", shared)

	result, err := Scan(realTempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	for _, runtime := range runtimes(result) {
		if runtime.Version == "42.0" {
			if runtime.Kernel != "42.0.1" {
				t.Fatalf("expected the older shared build on the line, got %+v", runtime)
			}
			return
		}
	}
	t.Fatalf("expected a 42.0 runtime, got %+v", runtimes(result))
}
