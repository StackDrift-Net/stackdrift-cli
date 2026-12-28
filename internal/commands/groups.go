package commands

import (
	"strings"

	"github.com/StackDrift-Net/stackdrift-cli/internal/api"
	"github.com/StackDrift-Net/stackdrift-cli/internal/config"
	"github.com/StackDrift-Net/stackdrift-cli/internal/detect"
	"github.com/StackDrift-Net/stackdrift-cli/internal/ui"
)

func cycleManifestSelection(dir string, primaries []detect.Manifest, cfg *config.ProjectConfig) []ui.Item {
	tracked := trackedGroupNames(cfg)
	items := make([]ui.Item, len(primaries))
	for i, m := range primaries {
		items[i] = ui.Item{Selected: tracked[groupNameFor(dir, m)]}
	}
	return items
}

// refreshTrackedGroups re-uploads a dependency group whose files have changed.
// A lock file is where a dependency version actually lives, so a group left at
// the contents of the first scan would report advisories against packages that
// were upgraded months ago.
func refreshTrackedGroups(
	client *api.Client,
	projectID int,
	dir string,
	primaries []detect.Manifest,
	all []detect.Manifest,
	deps *api.DependencySummary,
	refreshed map[string]bool,
	cfg *config.ProjectConfig,
) (int, error) {
	if deps == nil {
		return 0, nil
	}

	uploaded := 0
	for _, primary := range primaries {
		groupName := groupNameFor(dir, primary)
		if !trackedGroupNames(cfg)[groupName] || refreshed[groupName] {
			continue
		}
		if !isTrackedFile(dir, primary, primaries, cfg) {
			continue
		}
		refreshed[groupName] = true

		bundle := append([]detect.Manifest{primary}, supportingFor(primary, all)...)
		digest := manifestDigest(bundle)
		// Extra copies left by earlier builds only go when the group is sent
		// again, so an unchanged file is still uploaded while there are any
		if digest == storedDigest(cfg, groupName) && serverGroupCount(deps, groupName, primary.Ecosystem) <= 1 {
			continue
		}

		resp, err := uploadBundle(client, projectID, primary.Ecosystem, groupName, bundle)
		if err != nil {
			return uploaded, err
		}
		// The server kept what it had, so the digest stays old and the next
		// check sends the group again
		if len(resp.UnsupportedFiles) > 0 {
			ui.Println("  WARNING " + groupName + ": the server could not read " + strings.Join(resp.UnsupportedFiles, ", "))
			continue
		}

		setDigest(cfg, groupName, digest)
		ui.Println("  refreshed " + groupName)
		uploaded++
	}
	return uploaded, nil
}

func uploadBundle(client *api.Client, projectID int, ecosystem, groupName string, bundle []detect.Manifest) (*api.UploadManifestsResponse, error) {
	files := make([]api.ManifestFile, len(bundle))
	for i, m := range bundle {
		files[i] = api.ManifestFile{FileName: m.FileName, Content: m.Content}
	}
	return client.UploadManifests(projectID, api.UploadManifestsRequest{
		Ecosystem: ecosystem,
		GroupName: groupName,
		Files:     files,
	})
}

func serverGroupCount(deps *api.DependencySummary, name, ecosystem string) int {
	count := 0
	for _, group := range deps.Groups {
		if group.Name == name && strings.EqualFold(group.Ecosystem, ecosystem) {
			count++
		}
	}
	return count
}

// isTrackedFile says a manifest is the one its group was made from. Groups are
// named after a folder, so two folders called web share a name, and the server
// replaces by name. A lone manifest under a new path counts as the tracked one
// having moved, unless another linked path may still hold it.
func isTrackedFile(dir string, primary detect.Manifest, primaries []detect.Manifest, cfg *config.ProjectConfig) bool {
	groupName := groupNameFor(dir, primary)
	recorded := recordedManifests(cfg, groupName)
	if len(recorded) == 0 || recorded[manifestDisplay(dir, primary.Path)] {
		return true
	}
	if len(cfg.Paths) > 1 {
		return false
	}
	for _, other := range primaries {
		if groupNameFor(dir, other) == groupName && recorded[manifestDisplay(dir, other.Path)] {
			return false
		}
	}
	return true
}

func recordedManifests(cfg *config.ProjectConfig, groupName string) map[string]bool {
	recorded := map[string]bool{}
	for _, group := range cfg.DependencyGrp {
		if group.Name != groupName {
			continue
		}
		for _, name := range group.Manifests {
			recorded[name] = true
		}
	}
	return recorded
}
