package commands

import (
	"strconv"

	"github.com/StackDrift-Net/stackdrift-cli/internal/api"
	"github.com/StackDrift-Net/stackdrift-cli/internal/config"
	"github.com/StackDrift-Net/stackdrift-cli/internal/detect"
)

// reconcileTracked replaces the locally recorded state with what the project
// actually holds on the server, in both directions. Dropping entries the
// server no longer has lets them be added back; keeping entries it does have
// stops them being added a second time.
func reconcileTracked(client *api.Client, project *api.Project, cfg *config.ProjectConfig) (*api.DependencySummary, error) {
	cfg.Technologies = trackedFromServer(project.Technologies, cfg.Technologies)

	deps, err := client.GetDependencies(project.ID)
	if err != nil {
		return nil, err
	}
	cfg.DependencyGrp = mergeGroups(deps.Groups, cfg.DependencyGrp)
	return deps, nil
}

// trackedFromServer rebuilds the technology list outright, since the server's
// versions are authoritative. The bundled mark is the one thing only the link
// knows, so it carries over by id, or by name and version for a row that had
// no id yet.
func trackedFromServer(technologies []api.Technology, previous []config.TrackedTechnology) []config.TrackedTechnology {
	bundled := map[string]bool{}
	for _, t := range previous {
		if t.Bundled {
			bundled[strconv.Itoa(t.ID)] = t.ID != 0
			bundled[techKey(t.Name, t.Version)] = true
		}
	}

	tracked := make([]config.TrackedTechnology, 0, len(technologies))
	for _, t := range technologies {
		tracked = append(tracked, config.TrackedTechnology{
			ID:       t.ID,
			Name:     t.Name,
			Version:  t.Version,
			Kernel:   t.Kernel,
			Category: t.Category,
			Bundled:  bundled[strconv.Itoa(t.ID)] || bundled[techKey(t.Name, t.Version)],
		})
	}
	return tracked
}

// rememberBundledRows marks a tracked row the moment a self-contained app is
// seen carrying its line, so a later sweep that finds the app missing, as in
// the middle of a redeploy, never reads that as the runtime having moved
func rememberBundledRows(cfg *config.ProjectConfig, detected []detect.Technology) {
	apps := map[string]bool{}
	for _, t := range detected {
		if t.Bundled {
			apps[techKey(t.Name, t.Version)] = true
		}
	}
	for i, t := range cfg.Technologies {
		if apps[techKey(t.Name, t.Version)] {
			cfg.Technologies[i].Bundled = true
		}
	}
}

// mergeGroups keeps the local entry for a group the server still has, because
// only the local one remembers which files were uploaded, and adds a bare
// entry for a group created elsewhere. Each name is listed once however many
// copies either side holds, because two entries split the name from its digest.
func mergeGroups(server []api.DependencyGroupInfo, local []config.TrackedDependencyGroup) []config.TrackedDependencyGroup {
	known := make(map[string]config.TrackedDependencyGroup, len(local))
	for _, group := range local {
		if _, ok := known[group.Name]; !ok {
			known[group.Name] = group
		}
	}

	merged := make([]config.TrackedDependencyGroup, 0, len(server))
	listed := map[string]bool{}
	for _, group := range server {
		if listed[group.Name] {
			continue
		}
		listed[group.Name] = true

		if existing, ok := known[group.Name]; ok {
			merged = append(merged, existing)
			continue
		}
		merged = append(merged, config.TrackedDependencyGroup{
			Name:      group.Name,
			Ecosystem: group.Ecosystem,
		})
	}
	return merged
}
