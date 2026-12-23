// Package upgradelocation verifies where the application upgrade entry lives:
// after the catalogue publishes a higher version of an installed application,
// the app center carries the target version and the upgrade entry, while the
// run view and the update page carry neither the application's upgrade entry
// nor an update notice. The update page keeps its platform and extension
// upgrade entries (APPSTORE-AC-77, APPSTORE-C-79, UPDATER-C-1, TASK-C-2,
// APPSTORE-TC-169).
package upgradelocation

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	taskmanager "github.com/tsic404/kos-taskmanager/app"
	"github.com/tsic404/kos-updater/pkg/updater"
	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/markers"
	"github.com/tsic404/kosd/pkg/panel"
	"github.com/tsic404/kosd/pkg/write"
	"github.com/tsic404/kosd/tests/integration/harness"

	"github.com/tsic404/kos-appstore/appcenter"
	"github.com/tsic404/kos-appstore/declaration"
	"github.com/tsic404/kos-appstore/tests/integration/support"
)

const (
	ownerName = "owner"
	ownerPass = "owner-password"
	component = "appstore"
	sourceID  = "acceptance-catalogue"
	entryID   = "web"
	appName   = "site"
	// targetNamespace is where the package renders.
	targetNamespace = "apps"
)

// template renders the ConfigMap the package writes; the version it names is
// what the case reads downstream.
func template(version string) string {
	return `apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Name }}
  namespace: {{ .Namespace }}
data:
  version: "` + version + `"
`
}

// definition builds one definition pinned to its content digest.
func definition(t *testing.T, version, rendered string) v1beta1.ApplicationDefinitionSpec {
	t.Helper()
	declared := v1beta1.ApplicationDefinitionSpec{
		Package:  v1beta1.PackageIdentity{Version: version},
		Template: template(rendered),
	}
	digest, err := app.DefinitionDigest(declared)
	if err != nil {
		t.Fatalf("digest the definition: %v", err)
	}
	declared.Package.Digest = digest
	if err := app.ValidateDefinition(declared); err != nil {
		t.Fatalf("the definition is invalid: %v", err)
	}
	return declared
}

// offering declares one catalogue entry per definition under the fixture source.
func offering(declared v1beta1.ApplicationDefinitionSpec) extension.Declaration {
	return extension.Declaration{
		Identifier: sourceID,
		Version:    declared.Package.Version,
		Contributions: extension.Contributions{
			CatalogueSources: []extension.CatalogueSource{{
				ID:   sourceID,
				Sync: "pull",
				Entries: []extension.CatalogueEntry{{
					ID:         entryID,
					Display:    extension.CatalogueDisplay{Name: entryID},
					Definition: declared,
				}},
			}},
		},
	}
}

// shipped returns the declaration the appstore package ships.
func shipped(t *testing.T) extension.Declaration {
	t.Helper()
	declared, err := declaration.Declaration()
	if err != nil {
		t.Fatalf("build the appstore declaration: %v", err)
	}
	return declared
}

// runView returns the declaration the taskmanager package ships: the four
// pages the run view opens, so the case reads the product's own surface rather
// than a fixture that merely resembles it (TASK-C-2).
func runView() extension.Declaration {
	return extension.Declaration{
		Identifier:       taskmanager.Identifier,
		Version:          taskmanager.Version,
		FrameworkVersion: taskmanager.FrameworkVersion,
		Contributions: extension.Contributions{
			Pages: []extension.Page{
				taskmanager.OverviewPage(),
				taskmanager.ApplicationsPage(),
				taskmanager.DetailPage(),
				taskmanager.PodsPage(),
			},
		},
	}
}

// updaterReader wires the update page's reader into the same panel the
// production process assembles (KOSD-C-22, KOSD-C-53).
func updaterReader(cluster *harness.Cluster) func(*panel.Config) {
	return func(config *panel.Config) {
		config.Products = append(config.Products, panel.Product{
			Identifier: updater.Identifier,
			Readings:   &updater.Readings{Dynamic: cluster.Dynamic},
		})
	}
}

// page reads one declared page as the session receives it.
func page(t *testing.T, shell *harness.Shell, token, id string) map[string]any {
	t.Helper()
	return support.Page(t, shell, token, id)
}

// itemOf returns one item of a served page.
func itemOf(t *testing.T, served map[string]any, id string) map[string]any {
	t.Helper()
	for _, item := range harness.Items(t, served) {
		if harness.String(item, "id") == id {
			return item
		}
	}
	t.Fatalf("page %v carries no item %q", served["id"], id)
	return nil
}

// encoded renders one value as JSON for the absence assertions.
func encoded(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode the served value: %v", err)
	}
	return string(raw)
}

// actionsOf returns the page's declared actions as the session receives them.
func actionsOf(t *testing.T, served map[string]any) []map[string]any {
	t.Helper()
	listed, ok := served["actions"].([]any)
	if !ok {
		t.Fatalf("page %v carries no action list", served["id"])
	}
	actions := make([]map[string]any, 0, len(listed))
	for _, raw := range listed {
		action, _ := raw.(map[string]any)
		actions = append(actions, action)
	}
	return actions
}

// stampAttribution writes the attribution marker the framework's own update
// path requires on the definition the catalogue created: the pinned catalogue
// sync writes none at creation, so a later republish would be refused before
// this product reads anything.
func stampAttribution(t *testing.T, cluster *harness.Cluster) {
	t.Helper()
	resource := cluster.Dynamic.Resource(schema.GroupVersionResource{
		Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: "applicationdefinitions",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stored, err := resource.Get(ctx, entryID, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read definition %s: %v", entryID, err)
	}
	labels := stored.GetLabels()
	if labels[markers.ManagedBy] != "" {
		return
	}
	labels[markers.ManagedBy] = write.ManagedByValue
	stored.SetLabels(labels)
	if _, err := resource.Update(ctx, stored, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("stamp definition %s: %v", entryID, err)
	}
}

// TestUpgradeEntry__livesOnlyInTheAppCenter publishes a higher version,
// reads the app center, the run view and the update page as the Owner, and
// checks which surfaces carry the application's upgrade entry and notice
// (APPSTORE-AC-77, APPSTORE-TC-169).
func TestUpgradeEntry__livesOnlyInTheAppCenter(t *testing.T) {
	cluster := harness.Start(t)
	cluster.EnsureNamespace(t, targetNamespace)
	cluster.EnsureNamespace(t, api.SystemNamespace)

	configure, bind := support.Router(cluster)
	shell := cluster.StartShell(t, configure, updaterReader(cluster))
	token := shell.SignInOwner(t, ownerName, ownerPass)
	bind(shell)
	artifacts := extension.MemoryArtifacts{}
	shell.Use(cluster.InstallPackageWith(t, component, shipped(t), artifacts, shell.Retention()))
	shell.Use(cluster.InstallPackageWith(t, "taskmanager", runView(), artifacts, shell.Retention()))
	shell.Use(cluster.InstallPackageWith(t, updater.Identifier, updater.Declaration(), artifacts, shell.Retention()))
	installedDefinition := definition(t, "1.0.0", "one")
	shell.Use(cluster.InstallPackageWith(t, sourceID, offering(installedDefinition), artifacts, shell.Retention()))
	shell.SyncCatalogue(t)
	stampAttribution(t, cluster)

	// The installed application runs the offered package before the sync.
	method, path := harness.PageAction(t, appcenter.Page(), appcenter.InstallAction, appName, harness.Namespace)
	manifest := harness.ApplicationManifest(appName, harness.Namespace, entryID, targetNamespace, nil, nil)
	if status, body := shell.Call(t, method, path+"?namespace="+harness.Namespace, manifest, token); status != http.StatusAccepted {
		t.Fatalf("install %s = %d %v", appName, status, body)
	}
	controller := cluster.ApplicationController(t, app.Options{})
	if phase := cluster.SettleApplication(t, controller, appName, 5); phase != app.PhaseReady {
		t.Fatalf("phase = %q, want %q after the install", phase, app.PhaseReady)
	}

	// The catalogue publishes a higher version and completes the sync; no user
	// action follows it (APPSTORE-C-80).
	targetDefinition := definition(t, "2.0.0", "two")
	shell.Use(cluster.UpgradePackage(t, sourceID, offering(targetDefinition), artifacts))
	shell.SyncCatalogue(t)
	stampAttribution(t, cluster)

	// The app center carries the target version and the application's upgrade
	// entry on the instance row (APPSTORE-AC-77, KOSD-C-53).
	center := page(t, shell, token, appcenter.PageID)
	installedItem := itemOf(t, center, appcenter.InstalledItem)
	if rowWise, _ := installedItem["rowWise"].(bool); !rowWise {
		t.Fatalf("app-center installed item = %v, want row-wise instance rows", installedItem)
	}
	installed := support.Installed(t, shell, token)
	if len(installed) != 1 || harness.String(installed[0], "name") != appName {
		t.Fatalf("installed applications = %v, want only %q", installed, appName)
	}
	update, _ := installed[0]["update"].(map[string]any)
	if available, _ := update["available"].(bool); !available {
		t.Fatalf("update = %v, want the offered 2.0.0", update)
	}
	if version := harness.String(update, "version"); version != "2.0.0" {
		t.Fatalf("target version = %q, want %q", version, "2.0.0")
	}
	rows, _ := installedItem["rows"].([]any)
	var entry map[string]any
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		value, _ := row["value"].(map[string]any)
		if harness.String(value, "name") != appName {
			continue
		}
		if writable, _ := row["writable"].(bool); !writable {
			t.Fatalf("instance row = %v, want the session's upgrade entry", row)
		}
		entry, _ = row["entry"].(map[string]any)
	}
	if entry == nil {
		t.Fatalf("app-center installed rows = %v, want the upgrade entry on %q", rows, appName)
	}
	base := "/api/v1/instances/" + harness.Namespace + "/" + appName
	if entryMethod := harness.String(entry, "method"); entryMethod != http.MethodPost {
		t.Fatalf("upgrade entry method = %q, want POST", entryMethod)
	}
	if entryPath := harness.String(entry, "path"); entryPath != base+"/upgrade" {
		t.Fatalf("upgrade entry path = %q, want %q", entryPath, base+"/upgrade")
	}
	if action := harness.String(entry, "action"); action != appcenter.UpgradeAction {
		t.Fatalf("upgrade entry action = %q, want %q", action, appcenter.UpgradeAction)
	}
	preflight, _ := entry["preflight"].(map[string]any)
	if preflightPath := harness.String(preflight, "path"); preflightPath != base+"/upgrade-preflight" {
		t.Fatalf("upgrade preflight path = %q, want %q", preflightPath, base+"/upgrade-preflight")
	}
	if digest := harness.String(preflight, "body", "targetDigest"); digest != targetDefinition.Package.Digest {
		t.Fatalf("upgrade preflight target digest = %q, want %q", digest, targetDefinition.Package.Digest)
	}

	// Submitting the installed digest is refused: the preflight only accepts the
	// published target, so a stale digest cannot confirm an upgrade
	// (APPSTORE-C-84).
	actions := support.InstanceActions(t, cluster, shell)
	negotiated := map[string]string{
		"Authorization": "Bearer " + token,
		controlplane.InstanceActionProtocolHeader: controlplane.InstanceActionProtocolV1,
	}
	status, answer := actions.Call(t, http.MethodPost, base+"/upgrade-preflight",
		map[string]any{"targetDigest": installedDefinition.Package.Digest}, negotiated)
	if status != http.StatusOK {
		t.Fatalf("preflight of the installed digest = %d %v, want 200 with a refusal", status, answer)
	}
	refusal, _ := answer["refusal"].(map[string]any)
	if refusal == nil || harness.String(refusal, "code") != app.UpgradeRefusedTargetUnavailable {
		t.Fatalf("preflight of the installed digest = %v, want the target-unavailable refusal", answer)
	}
	if _, present := answer["confirmation"]; present {
		t.Fatalf("preflight of the installed digest = %v, want no confirmation", answer)
	}

	// The run view's application page lists the installed application and the
	// catalogue entries, but carries no application upgrade entry and no update
	// notice: its installed value names neither the target version nor an
	// update, and no action asks for an upgrade (TASK-C-2, APPSTORE-C-79).
	run := page(t, shell, token, taskmanager.PageApplications)
	runInstalled := itemOf(t, run, taskmanager.ItemInstalled)
	// The absence below proves something only if the page actually lists the
	// installed application: an empty or mis-scoped list would satisfy it too.
	value, _ := runInstalled["value"].(map[string]any)
	applications, _ := value["applications"].([]any)
	carried := false
	for _, raw := range applications {
		application, _ := raw.(map[string]any)
		if harness.String(application, "name") != appName {
			continue
		}
		carried = true
		if phase := harness.String(application, "phase"); phase != app.PhaseReady {
			t.Fatalf("run view application phase = %q, want %q", phase, app.PhaseReady)
		}
	}
	if !carried {
		t.Fatalf("run view installed value = %v, want the installed %q", runInstalled["value"], appName)
	}
	rendered := encoded(t, runInstalled["value"])
	for _, forbidden := range []string{"2.0.0", "更新", "upgrade", "update"} {
		if strings.Contains(strings.ToLower(rendered), strings.ToLower(forbidden)) {
			t.Fatalf("run view installed value carries %q: %s", forbidden, rendered)
		}
	}
	for _, action := range actionsOf(t, run) {
		id := strings.ToLower(harness.String(action, "id"))
		path := harness.String(action, "entry", "path")
		if strings.Contains(id, "upgrade") || path == appcenter.ApplicationPath {
			t.Fatalf("run view declares an application upgrade entry: %v", action)
		}
	}
	for _, item := range harness.Items(t, run) {
		label := harness.String(item, "label")
		if strings.Contains(label, "升级入口") || strings.Contains(label, "更新提示") {
			t.Fatalf("run view item = %v, want no upgrade or update entry", item)
		}
		if harness.String(item, "action") == appcenter.UpgradeAction {
			t.Fatalf("run view item = %v, want no app-center upgrade action", item)
		}
	}

	// The update page keeps exactly its platform and extension entries, and
	// carries no application upgrade entry or notice (UPDATER-C-1).
	updates := page(t, shell, token, updater.PageUpdates)
	ids := []string{}
	for _, action := range actionsOf(t, updates) {
		ids = append(ids, harness.String(action, "id"))
		if path := harness.String(action, "entry", "path"); path == appcenter.ApplicationPath {
			t.Fatalf("update page declares the application write: %v", action)
		}
	}
	slices.Sort(ids)
	wantActions := []string{updater.ActionPreflight, updater.ActionUpgrade}
	slices.Sort(wantActions)
	if !slices.Equal(ids, wantActions) {
		t.Fatalf("update page actions = %v, want the platform and extension entries %v", ids, wantActions)
	}
	itemIDs := []string{}
	for _, item := range harness.Items(t, updates) {
		itemIDs = append(itemIDs, harness.String(item, "id"))
	}
	slices.Sort(itemIDs)
	wantItems := append([]string{}, updater.UpdateItems...)
	slices.Sort(wantItems)
	if !slices.Equal(itemIDs, wantItems) {
		t.Fatalf("update page items = %v, want %v", itemIDs, wantItems)
	}
	updatePage := encoded(t, updates)
	if strings.Contains(updatePage, appcenter.ApplicationPath) {
		t.Fatalf("update page carries the application write path: %s", updatePage)
	}
	// The platform entries are actions, not display items, so the absence above
	// cannot be satisfied by an empty page (UPDATER-C-6).
	for _, action := range actionsOf(t, updates) {
		if path := harness.String(action, "entry", "path"); path == "" || path == "/" {
			t.Fatalf("update page action = %v, want the control-plane write it names", action)
		}
	}
}
