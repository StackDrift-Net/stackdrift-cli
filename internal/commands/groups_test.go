package commands

import (
	"net/http"
	"testing"

	"github.com/StackDrift-Net/stackdrift-cli/internal/api"
	"github.com/StackDrift-Net/stackdrift-cli/internal/config"
	"github.com/StackDrift-Net/stackdrift-cli/internal/detect"
)

func webManifest() []detect.Manifest {
	return []detect.Manifest{
		{Ecosystem: "Npm", FileName: "package.json", Path: "/app/web/package.json", Content: "{}", Primary: true},
	}
}

func countingUploads(t *testing.T, calls *int) *api.Client {
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		*calls++
		_, _ = w.Write([]byte(`{"summary":{"totalCount":0,"groups":[]},"unsupportedFiles":[],"emptyFiles":[]}`))
	})
}

func serverCopies(name string, count int) *api.DependencySummary {
	deps := &api.DependencySummary{}
	for i := 0; i < count; i++ {
		deps.Groups = append(deps.Groups, api.DependencyGroupInfo{ID: i + 1, Name: name, Ecosystem: "Npm"})
	}
	return deps
}

func refresh(t *testing.T, client *api.Client, deps *api.DependencySummary, cfg *config.ProjectConfig) int {
	t.Helper()
	all := webManifest()
	uploaded, err := refreshTrackedGroups(client, 1, "/app", all, all, deps, map[string]bool{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return uploaded
}

func TestMergeGroups_SeveralServerCopies_TracksTheNameOnce(t *testing.T) {
	merged := mergeGroups(serverCopies("web npm", 3).Groups, nil)

	if len(merged) != 1 {
		t.Fatalf("expected one entry, got %+v", merged)
	}
}

// Links written by earlier builds hold one entry per copy, with the digest on
// the first of them only
func TestMergeGroups_DuplicatedLink_KeepsTheRecordedDigest(t *testing.T) {
	local := []config.TrackedDependencyGroup{{Name: "web npm", Digest: "abc"}, {Name: "web npm"}}

	merged := mergeGroups(serverCopies("web npm", 1).Groups, local)

	if len(merged) != 1 || merged[0].Digest != "abc" {
		t.Fatalf("expected the digest kept, got %+v", merged)
	}
}

func TestRefreshTrackedGroups_UnchangedSinceTheFirstScan_UploadsNothing(t *testing.T) {
	calls := 0
	client := countingUploads(t, &calls)
	all := webManifest()
	name := groupNameFor("/app", all[0])
	cfg := &config.ProjectConfig{ProjectID: 1}
	if err := applyManifests(client, 1, "/app", all, all, selected(1, 0), cfg, func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	uploaded := refresh(t, client, serverCopies(name, 1), cfg)

	if uploaded != 0 || calls != 1 {
		t.Fatalf("expected only the first upload, got %d refreshed and %d calls", uploaded, calls)
	}
}

func TestRefreshTrackedGroups_ChangedFile_Uploads(t *testing.T) {
	calls := 0
	name := groupNameFor("/app", webManifest()[0])
	cfg := &config.ProjectConfig{DependencyGrp: []config.TrackedDependencyGroup{{Name: name, Digest: "old"}}}

	if uploaded := refresh(t, countingUploads(t, &calls), serverCopies(name, 1), cfg); uploaded != 1 {
		t.Fatalf("expected one refresh, got %d", uploaded)
	}
}

// An upload is what makes the server drop the extra copies, so an unchanged
// group is still sent while more than one is there
func TestRefreshTrackedGroups_UnchangedButCopied_UploadsToClearTheCopies(t *testing.T) {
	calls := 0
	all := webManifest()
	name := groupNameFor("/app", all[0])
	cfg := &config.ProjectConfig{DependencyGrp: []config.TrackedDependencyGroup{{Name: name, Digest: manifestDigest(all)}}}

	if uploaded := refresh(t, countingUploads(t, &calls), serverCopies(name, 2), cfg); uploaded != 1 {
		t.Fatalf("expected one refresh, got %d", uploaded)
	}
}

func TestRefreshTrackedGroups_SameNameInAnotherEcosystem_IsNotACopy(t *testing.T) {
	calls := 0
	all := webManifest()
	name := groupNameFor("/app", all[0])
	deps := serverCopies(name, 1)
	deps.Groups = append(deps.Groups, api.DependencyGroupInfo{ID: 9, Name: name, Ecosystem: "NuGet"})
	cfg := &config.ProjectConfig{DependencyGrp: []config.TrackedDependencyGroup{{Name: name, Digest: manifestDigest(all)}}}

	if uploaded := refresh(t, countingUploads(t, &calls), deps, cfg); uploaded != 0 {
		t.Fatalf("expected nothing sent, got %d", uploaded)
	}
}

func twoWebFolders() []detect.Manifest {
	return []detect.Manifest{
		{Ecosystem: "Npm", FileName: "package.json", Path: "/app/a/web/package.json", Content: "first", Primary: true},
		{Ecosystem: "Npm", FileName: "package.json", Path: "/app/b/web/package.json", Content: "second", Primary: true},
	}
}

func refreshedContent(t *testing.T, paths []string, manifests []string, found []detect.Manifest) string {
	t.Helper()
	sent := ""
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var req api.UploadManifestsRequest
		_ = decodeJSON(r, &req)
		sent += req.Files[0].Content
		_, _ = w.Write([]byte(`{"summary":{"groups":[]}}`))
	})
	name := groupNameFor("/app", found[0])
	cfg := &config.ProjectConfig{
		Paths:         paths,
		DependencyGrp: []config.TrackedDependencyGroup{{Name: name, Manifests: manifests, Digest: "old"}},
	}
	if _, err := refreshTrackedGroups(client, 1, "/app", found, found, serverCopies(name, 1), map[string]bool{}, cfg); err != nil {
		t.Fatal(err)
	}
	return sent
}

// The server replaces by name, so sending the other folder would swap the
// tracked packages for somebody else's
func TestRefreshTrackedGroups_TwoFoldersOfOneName_SendsTheTrackedOne(t *testing.T) {
	tracked := []string{manifestDisplay("/app", "/app/b/web/package.json")}

	if sent := refreshedContent(t, []string{"/app"}, tracked, twoWebFolders()); sent != "second" {
		t.Fatalf("expected the tracked folder sent, got %q", sent)
	}
}

func TestRefreshTrackedGroups_TrackedFolderInAnotherPath_SendsNothing(t *testing.T) {
	tracked := []string{manifestDisplay("/app", "/app/c/web/package.json")}

	if sent := refreshedContent(t, []string{"/app", "/srv"}, tracked, twoWebFolders()[:1]); sent != "" {
		t.Fatalf("expected nothing sent, got %q", sent)
	}
}

func TestRefreshTrackedGroups_FolderMoved_StillRefreshes(t *testing.T) {
	tracked := []string{manifestDisplay("/app", "/app/old/web/package.json")}

	if sent := refreshedContent(t, []string{"/app"}, tracked, twoWebFolders()[:1]); sent != "first" {
		t.Fatalf("expected the moved folder sent, got %q", sent)
	}
}

// The server keeps the old contents when it cannot read a file, so the group
// has to be sent again at the next check
func TestRefreshTrackedGroups_ServerCouldNotReadAFile_TriesAgainNextTime(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"summary":{"groups":[]},"unsupportedFiles":["package-lock.json"]}`))
	})
	name := groupNameFor("/app", webManifest()[0])
	cfg := &config.ProjectConfig{DependencyGrp: []config.TrackedDependencyGroup{{Name: name, Digest: "old"}}}

	refreshed := refresh(t, client, serverCopies(name, 1), cfg)

	if refreshed != 0 || storedDigest(cfg, name) != "old" {
		t.Fatalf("expected the digest left alone, got %d refreshed and %q", refreshed, storedDigest(cfg, name))
	}
}
