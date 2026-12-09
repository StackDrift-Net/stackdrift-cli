package detect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// A self-contained app carries its own runtime, picked at publish time and
// changed only by publishing again, and the runtime config beside it names the build
const dotNetRuntimeName = ".NET Core Runtime"

const runtimeConfigSuffix = ".runtimeconfig.json"

// The native runtime a self-contained publish puts beside the app, one per platform
var nativeRuntimeFiles = []string{"libcoreclr.so", "libcoreclr.dylib", "coreclr.dll"}

// The website refuses a longer build, and a refused build aborts a whole sweep
const maxBuildLength = 100

const utf8ByteOrderMark = "\ufeff"

func isRuntimeConfig(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), runtimeConfigSuffix)
}

// detectSelfContainedApp reports the runtime an app was published with, while a
// framework dependent app runs on a shared install found on its own
func detectSelfContainedApp(result *Result, path, source string) {
	dir := filepath.Dir(path)
	if !hasNativeRuntime(dir) || isSupersededRelease(dir) {
		return
	}

	version, readable := bundledRuntime(path)
	switch {
	case version != "":
		addBundledRuntime(result, version, source)
	case !readable:
		// Said out loud, since an app that is plainly installed and then
		// missing from the list reads as the scan failing to find it
		result.Notes = append(result.Notes, "Not listing the .NET runtime of the app in "+dir+
			". Its "+filepath.Base(path)+" could not be read, so the runtime it carries is unknown.")
	}
}

// bundledRuntime reads the base runtime from a runtime config, unreadable when
// the file could not be read or parsed at all
func bundledRuntime(path string) (version string, readable bool) {
	content, ok := readCapped(path)
	if !ok {
		return "", false
	}
	content = strings.TrimPrefix(content, utf8ByteOrderMark)

	var doc struct {
		RuntimeOptions struct {
			IncludedFrameworks []struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"includedFrameworks"`
		} `json:"runtimeOptions"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return "", false
	}

	// ASP.NET Core is listed too, and is a layer of the same release
	for _, framework := range doc.RuntimeOptions.IncludedFrameworks {
		if !strings.EqualFold(framework.Name, "Microsoft.NETCore.App") {
			continue
		}
		version := strings.TrimSpace(framework.Version)
		if len(version) > maxBuildLength || !dotNetVersionDirRe.MatchString(version) {
			return "", true
		}
		return version, true
	}
	return "", true
}

// isSupersededRelease skips the old releases Capistrano and Deployer keep under
// releases/ when a current link beside them points at another one
func isSupersededRelease(dir string) bool {
	for child, parent := dir, filepath.Dir(dir); parent != child; child, parent = parent, filepath.Dir(parent) {
		if filepath.Base(parent) != "releases" {
			continue
		}
		current, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(parent), "current"))
		if err != nil {
			return false
		}
		release, err := filepath.EvalSymlinks(child)
		return err == nil && release != current
	}
	return false
}

func hasNativeRuntime(dir string) bool {
	for _, name := range nativeRuntimeFiles {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// addBundledRuntime keeps one row per line on its oldest build, since separate
// copies never roll forward onto each other
func addBundledRuntime(result *Result, version, source string) {
	line := dotNetLine(version)
	for i, tech := range result.Technologies {
		if !tech.Bundled || tech.Name != dotNetRuntimeName || tech.Version != line {
			continue
		}
		if compareBuilds(version, tech.Kernel) < 0 {
			result.Technologies[i].Kernel = version
			result.Technologies[i].Source = source
		}
		return
	}

	result.Technologies = append(result.Technologies, Technology{
		Name:     dotNetRuntimeName,
		Version:  line,
		Kernel:   version,
		Category: "Framework",
		Source:   source,
		Bundled:  true,
	})
}

// lineCopies is what the copies of one runtime line on the machine add up to
type lineCopies struct {
	build      string
	source     string
	allBundled bool
}

// alignMachineRuntimes gives every copy of a line on the machine the oldest
// build among them, so whichever row the dedupe keeps carries it. The row is
// bundled only when every copy is, since a shared install is something the
// watcher may move, and a machine row names the copy whose build it carries
func alignMachineRuntimes(techs []Technology) []Technology {
	lines := copiesByLine(techs)
	for i := range techs {
		if line := lines[techs[i].Version]; line != nil && isMachineRuntime(techs[i]) {
			line.applyTo(&techs[i])
		}
	}
	return techs
}

func copiesByLine(techs []Technology) map[string]*lineCopies {
	lines := map[string]*lineCopies{}
	for _, tech := range techs {
		if !isMachineRuntime(tech) {
			continue
		}
		line := lines[tech.Version]
		if line == nil {
			line = &lineCopies{allBundled: true}
			lines[tech.Version] = line
		}
		line.add(tech)
	}
	return lines
}

func (line *lineCopies) add(tech Technology) {
	line.allBundled = line.allBundled && tech.Bundled
	if tech.Kernel != "" && (line.build == "" || compareBuilds(tech.Kernel, line.build) < 0) {
		line.build, line.source = tech.Kernel, tech.Source
	}
}

func (line *lineCopies) applyTo(tech *Technology) {
	if line.build == "" {
		return
	}
	tech.Kernel = line.build
	tech.Bundled = line.allBundled
	if IsHostSource(tech.Source) && IsHostSource(line.source) {
		tech.Source = line.source
	}
}

// A runtime installed on this machine, whether shared or carried by an app,
// as opposed to an image or a project's target framework
func isMachineRuntime(tech Technology) bool {
	return tech.Name == dotNetRuntimeName && (tech.Bundled || IsHostSource(tech.Source))
}

func markResultUncertain(result *Result, name string) {
	for _, existing := range result.Uncertain {
		if existing == name {
			return
		}
	}
	result.Uncertain = append(result.Uncertain, name)
}
