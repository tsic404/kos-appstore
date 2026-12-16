// Package sourceremoval verifies that removing the appstore component removes its
// entries and its page while the application installed from one of them stays,
// and that the application's upgrade path is marked as missing its source
// (APPSTORE-AC-4, APPSTORE-TC-10).
package sourceremoval

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/catalogue"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/tests/integration/harness"

	"github.com/tsic404/kos-appstore/appcenter"
	"github.com/tsic404/kos-appstore/declaration"
	"github.com/tsic404/kos-appstore/tests/integration/support"
)

const (
	ownerName   = "owner"
	ownerPass   = "owner-password"
	appName     = "cache"
	definition  = "redis"
	component   = "appstore"
	appCenterID = "app-center"
)

// TestSourceRemoval__keepsTheInstalledApplicationAndMarksItsUpgradePathSourceMissing removes the source and checks
// the entries and the page are gone, the application is untouched and its upgrade
// path names the missing source (APPSTORE-TC-10).
func TestSourceRemoval__keepsTheInstalledApplicationAndMarksItsUpgradePathSourceMissing(t *testing.T) {
	cluster := harness.Start(t)
	configure, bind := support.Router(cluster, nil)
	shell := cluster.StartShell(t, configure)
	token := shell.SignInOwner(t, ownerName, ownerPass)
	bind(shell)
	artifacts := extension.MemoryArtifacts{}
	installed := cluster.InstallPackageWith(t, component, shipped(t), artifacts, shell.Retention())
	shell.Use(installed)
	shell.SyncCatalogue(t)

	// The page appears with its component, and the entry installs an
	// application (KOSD-AC-72).
	if !pageListed(t, shell, token) {
		t.Fatal("the app-center page is missing while its component is installed")
	}
	status, body := shell.Call(t, http.MethodPost, "/api/v1/resources/Application",
		harness.ApplicationManifest(appName, harness.Namespace, definition, harness.Namespace, nil, nil), token)
	if status != http.StatusAccepted {
		t.Fatalf("install the entry = %d %v", status, body)
	}
	// The application's controller is what renders the workload, so it runs
	// before the baseline below is taken: the removal is judged on a settled
	// application, not on one still waiting for its first reconcile.

	// The installed application renders a real downstream before anything is
	// removed: the control plane's own controller applies the definition's
	// template, so the Deployment and its Service carry the workload the
	// definition declares (APPSTORE-AC-4, KOSD-C-32). Reading them here is what
	// makes the later "the downstream is untouched" claim checkable — a removal
	// that withdrew them without writing the application would otherwise pass.
	controller := cluster.ApplicationController(t, app.Options{})
	if phase := cluster.SettleApplication(t, controller, appName, 5); phase != app.PhaseReady {
		t.Fatalf("installed phase = %q, want %q before the removal", phase, app.PhaseReady)
	}
	ctx := context.Background()
	rendered, err := cluster.Kube.AppsV1().Deployments(harness.Namespace).Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the downstream Deployment: %v", err)
	}
	if rendered.Spec.Replicas == nil || *rendered.Spec.Replicas != 1 {
		t.Fatalf("downstream replicas = %v, want the definition's default 1", rendered.Spec.Replicas)
	}
	containers := rendered.Spec.Template.Spec.Containers
	if len(containers) != 1 || containers[0].Image != "redis:7.4" {
		t.Fatalf("downstream containers = %+v, want the definition's image redis:7.4", containers)
	}
	exposed, err := cluster.Kube.CoreV1().Services(harness.Namespace).Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the downstream Service: %v", err)
	}
	if len(exposed.Spec.Ports) != 1 || exposed.Spec.Ports[0].Port != 6379 {
		t.Fatalf("downstream Service ports = %+v, want the definition's 6379", exposed.Spec.Ports)
	}

	// The baseline the removal must leave alone: the stored application object.
	before := cluster.Get(t, "v1beta1", "Application", appName)

	// While the source is installed, the page item the window renders carries
	// the upgrade path of the installed application (APPSTORE-C-31).
	if paths := support.Upgrades(t, shell, token); len(paths) != 1 {
		t.Fatalf("page upgrade paths = %v, want the one installed application", paths)
	}

	// Removing the component withdraws the source: the entry and the page
	// disappear and the definition is no longer offered. The upgrade judgement
	// stays readable from the catalogue read model, which the gone page can no
	// longer carry.
	cluster.DeleteComponent(t, component)
	shell.Use(cluster.ExtensionStateWith(t, artifacts, shell.Retention()))
	shell.SyncCatalogue(t)

	status, body = shell.Call(t, http.MethodGet, "/api/v1/catalogue/entries", nil, token)
	if status != http.StatusOK {
		t.Fatalf("list entries after the removal = %d %v", status, body)
	}
	if entries := harness.Items(t, body); len(entries) != 0 {
		t.Fatalf("entries after the removal = %v, want none", entries)
	}
	if pageListed(t, shell, token) {
		t.Fatal("the app-center page outlived its component")
	}

	// The application is unchanged: same spec and same stored object.
	after := cluster.Get(t, "v1beta1", "Application", appName)
	if after.GetResourceVersion() != before.GetResourceVersion() {
		t.Fatalf("the application changed when its source was removed: %s -> %s",
			before.GetResourceVersion(), after.GetResourceVersion())
	}

	// The downstream the application rendered is not what the removal takes: the
	// same two objects are still stored, with the same identity and the same
	// content. A removal that withdrew them, or rewrote them, fails here even
	// though the application object was left alone (APPSTORE-AC-4, APPSTORE-TC-10).
	kept, err := cluster.Kube.AppsV1().Deployments(harness.Namespace).Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the downstream Deployment did not survive the removal: %v", err)
	}
	if kept.UID != rendered.UID {
		t.Fatalf("downstream Deployment identity changed: %s -> %s", rendered.UID, kept.UID)
	}
	if !reflect.DeepEqual(kept.Spec, rendered.Spec) {
		t.Fatalf("downstream Deployment changed: %+v -> %+v", rendered.Spec, kept.Spec)
	}
	keptService, err := cluster.Kube.CoreV1().Services(harness.Namespace).Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the downstream Service did not survive the removal: %v", err)
	}
	if keptService.UID != exposed.UID || !reflect.DeepEqual(keptService.Spec, exposed.Spec) {
		t.Fatalf("downstream Service changed: %s %+v -> %s %+v",
			exposed.UID, exposed.Spec.Ports, keptService.UID, keptService.Spec.Ports)
	}

	status, body = shell.Call(t, http.MethodGet, "/api/v1/catalogue/upgrades", nil, token)
	if status != http.StatusOK {
		t.Fatalf("list upgrade paths = %d %v", status, body)
	}
	upgrades := harness.Items(t, body)
	if len(upgrades) != 1 {
		t.Fatalf("upgrade paths = %v, want the one installed application", upgrades)
	}
	if state := harness.String(upgrades[0], "state"); state != catalogue.UpgradeSourceMissing {
		t.Fatalf("upgrade state = %q, want %q", state, catalogue.UpgradeSourceMissing)
	}
	if ref := harness.String(upgrades[0], "definition"); ref != definition {
		t.Fatalf("upgrade definition = %q, want %q", ref, definition)
	}
	if name := harness.String(upgrades[0], "name"); name != appName {
		t.Fatalf("upgrade application = %q, want %q", name, appName)
	}

	// Reinstalling goes through the channel that installed it: the same package
	// declaration and artifact source, no dedicated entry point (KOSD-AC-72,
	// KOSD-TC-157).
	reinstalled := cluster.InstallPackageWith(t, component, shipped(t), artifacts, shell.Retention())
	shell.Use(reinstalled)
	shell.SyncCatalogue(t)
	if !pageListed(t, shell, token) {
		t.Fatal("the app-center page did not return after the reinstall")
	}
	status, body = shell.Call(t, http.MethodGet, "/api/v1/catalogue/entries", nil, token)
	if status != http.StatusOK {
		t.Fatalf("list entries after the reinstall = %d %v", status, body)
	}
	if entries := harness.Items(t, body); len(entries) == 0 {
		t.Fatalf("entries after the reinstall = %v, want the source's entries back", entries)
	}
	restored := cluster.Get(t, "v1beta1", "Application", appName)
	if restored.GetResourceVersion() != before.GetResourceVersion() {
		t.Fatalf("the reinstall changed the installed application: %s -> %s",
			before.GetResourceVersion(), restored.GetResourceVersion())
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

// pageListed reports whether the app-center page is among the pages the shell
// serves.
func pageListed(t *testing.T, shell *harness.Shell, token string) bool {
	t.Helper()
	status, body := shell.Call(t, http.MethodGet, "/api/v1/pages", nil, token)
	if status != http.StatusOK {
		t.Fatalf("list pages = %d %v", status, body)
	}
	for _, page := range harness.Items(t, body) {
		if harness.String(page, "id") == appcenter.PageID {
			return true
		}
	}
	return false
}

// pageUpgradeState reads the served app-center upgrades value and returns the
// state of the first upgrade path.
func pageUpgradeState(t *testing.T, shell *harness.Shell, token string) string {
	t.Helper()
	paths := support.Upgrades(t, shell, token)
	if len(paths) != 1 {
		t.Fatalf("page upgrade paths = %v, want the one installed application", paths)
	}
	return harness.String(paths[0], "state")
}
