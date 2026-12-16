// Package upgradeexecution verifies the executable and blocked upgrade surfaces of
// APPSTORE-AC-81: an application with no sensitive parameter completes an
// upgrade from the installed list, the page reports the target version and the
// settled result, another application whose sensitive parameter is set is
// served only the mask and keeps the upgrade blocked without a bypass, and a
// read-only account cannot submit the change (APPSTORE-AC-81, APPSTORE-C-79,
// APPSTORE-C-81, APPSTORE-C-82, APPSTORE-TC-172).
package upgradeexecution

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/markers"
	"github.com/tsic404/kosd/pkg/write"
	"github.com/tsic404/kosd/tests/integration/harness"

	"github.com/tsic404/kos-appstore/appcenter"
	"github.com/tsic404/kos-appstore/declaration"
	"github.com/tsic404/kos-appstore/tests/integration/support"
)

const (
	ownerName  = "owner"
	ownerPass  = "owner-password"
	guestName  = "guest"
	guestPass  = "guest-password"
	component  = "appstore"
	sourceID   = "acceptance-catalogue"
	openEntry  = "open"
	guardEntry = "guarded"
	openApp    = "open-app"
	guardApp   = "guard-app"
	// targetNamespace is where the packages render.
	targetNamespace = "apps"
	// secret is distinctive enough that a substring match is decisive.
	secret = "kq7rzm-vtp2xa-4n8wcd-1h6j"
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
  mode: "{{ .Config.mode }}"
`
}

// definition builds one definition pinned to its content digest. guarded
// entries declare the sensitive field the other entry does not.
func definition(t *testing.T, version string, guarded bool) v1beta1.ApplicationDefinitionSpec {
	t.Helper()
	config := []v1beta1.ConfigField{{Name: "mode", Type: app.TypeString}}
	if guarded {
		config = append(config, v1beta1.ConfigField{Name: "token", Type: app.TypeString, Sensitive: true})
	}
	declared := v1beta1.ApplicationDefinitionSpec{
		Package:  v1beta1.PackageIdentity{Version: version},
		Template: template(version),
		Config:   config,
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

// offering declares both entries at one package version under the fixture
// source.
func offering(t *testing.T, version string) extension.Declaration {
	t.Helper()
	return extension.Declaration{
		Identifier: sourceID,
		Version:    version,
		Contributions: extension.Contributions{
			CatalogueSources: []extension.CatalogueSource{{
				ID:   sourceID,
				Sync: "pull",
				Entries: []extension.CatalogueEntry{
					{ID: openEntry, Display: extension.CatalogueDisplay{Name: "Open"}, Definition: definition(t, version, false)},
					{ID: guardEntry, Display: extension.CatalogueDisplay{Name: "Guarded"}, Definition: definition(t, version, true)},
				},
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

// stampAttribution writes the attribution marker the framework's own update
// path requires on the definitions the catalogue created.
func stampAttribution(t *testing.T, cluster *harness.Cluster) {
	t.Helper()
	resource := cluster.Dynamic.Resource(schema.GroupVersionResource{
		Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: "applicationdefinitions",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, name := range []string{openEntry, guardEntry} {
		stored, err := resource.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("read definition %s: %v", name, err)
		}
		labels := stored.GetLabels()
		if labels[markers.ManagedBy] != "" {
			continue
		}
		labels[markers.ManagedBy] = write.ManagedByValue
		stored.SetLabels(labels)
		if _, err := resource.Update(ctx, stored, metav1.UpdateOptions{}); err != nil {
			t.Fatalf("stamp definition %s: %v", name, err)
		}
	}
}

// install installs one application from its entry through the page's declared
// write and waits for it to settle.
func install(t *testing.T, cluster *harness.Cluster, shell *harness.Shell, token, name, entry string, config map[string]any) {
	t.Helper()
	method, path := harness.PageAction(t, appcenter.Page(), appcenter.InstallAction, name, harness.Namespace)
	manifest := harness.ApplicationManifest(name, harness.Namespace, entry, targetNamespace, config, nil)
	if status, body := shell.Call(t, method, path+"?namespace="+harness.Namespace, manifest, token); status != http.StatusAccepted {
		t.Fatalf("install %s = %d %v", name, status, body)
	}
	if phase := cluster.SettleApplication(t, cluster.ApplicationController(t, app.Options{}), name, 5); phase != app.PhaseReady {
		t.Fatalf("phase of %s = %q, want %q after the install", name, phase, app.PhaseReady)
	}
}

// upgrade submits the page's upgrade write with the target config and waits for
// the application to settle.
func upgrade(t *testing.T, cluster *harness.Cluster, shell *harness.Shell, token, name, entry string, config map[string]any) {
	t.Helper()
	method, path := harness.PageAction(t, appcenter.Page(), appcenter.UpgradeAction, name, harness.Namespace)
	if method != http.MethodPut {
		t.Fatalf("upgrade action = %s, want a PUT", method)
	}
	body := harness.ApplicationManifest(name, harness.Namespace, entry, targetNamespace, config, nil)
	body["metadata"] = map[string]any{
		"name":            name,
		"namespace":       harness.Namespace,
		"labels":          map[string]any{"managed-by": "kosd"},
		"resourceVersion": cluster.Get(t, "v1beta1", "Application", name).GetResourceVersion(),
	}
	if status, answer := shell.Call(t, method, path+"/"+name+"?namespace="+harness.Namespace, body, token); status != http.StatusAccepted {
		t.Fatalf("request the upgrade of %s = %d %v", name, status, answer)
	}
	if phase := cluster.SettleApplication(t, cluster.ApplicationController(t, app.Options{}), name, 5); phase != app.PhaseReady {
		t.Fatalf("phase of %s = %q, want %q after the upgrade", name, phase, app.PhaseReady)
	}
}

// downstreamVersion reads the version the rendered ConfigMap carries.
func downstreamVersion(t *testing.T, cluster *harness.Cluster, name string) string {
	t.Helper()
	configMap, err := cluster.Kube.CoreV1().ConfigMaps(targetNamespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the downstream ConfigMap of %s: %v", name, err)
	}
	return configMap.Data["version"]
}

// updateOf returns one served application's update value.
func updateOf(t *testing.T, shell *harness.Shell, token, name string) map[string]any {
	t.Helper()
	for _, application := range support.Installed(t, shell, token) {
		if harness.String(application, "name") != name {
			continue
		}
		update, ok := application["update"].(map[string]any)
		if !ok {
			t.Fatalf("application %s carries no update value", name)
		}
		return update
	}
	t.Fatalf("the served page carries no installed application %q", name)
	return nil
}

// TestUpgradeExecution__completesTheExecutablePathAndBlocksTheSensitiveOne completes one upgrade, keeps the
// sensitive application blocked without reading its value back, and checks that
// a read-only account cannot submit the same change (APPSTORE-AC-81,
// APPSTORE-TC-172).
func TestUpgradeExecution__completesTheExecutablePathAndBlocksTheSensitiveOne(t *testing.T) {
	cluster := harness.Start(t)
	cluster.EnsureNamespace(t, targetNamespace)
	cluster.EnsureNamespace(t, api.SystemNamespace)

	configure, bind := support.Router(cluster, nil)
	shell := cluster.StartShell(t, configure)
	token := shell.SignInOwner(t, ownerName, ownerPass)
	bind(shell)
	artifacts := extension.MemoryArtifacts{}
	shell.Use(cluster.InstallPackageWith(t, component, shipped(t), artifacts, shell.Retention()))
	shell.Use(cluster.InstallPackageWith(t, sourceID, offering(t, "1.0.0"), artifacts, shell.Retention()))
	shell.SyncCatalogue(t)
	stampAttribution(t, cluster)

	install(t, cluster, shell, token, openApp, openEntry, map[string]any{"mode": "one"})
	install(t, cluster, shell, token, guardApp, guardEntry, map[string]any{"mode": "one", "token": secret})
	if version := downstreamVersion(t, cluster, openApp); version != "1.0.0" {
		t.Fatalf("downstream version = %q, want %q before the upgrade", version, "1.0.0")
	}

	// The catalogue publishes 2.0.0 and completes the sync; both applications
	// show the target version with no user action (APPSTORE-C-79).
	shell.Use(cluster.UpgradePackage(t, sourceID, offering(t, "2.0.0"), artifacts))
	shell.SyncCatalogue(t)
	stampAttribution(t, cluster)
	for _, name := range []string{openApp, guardApp} {
		update := updateOf(t, shell, token, name)
		if available, _ := update["available"].(bool); !available {
			t.Fatalf("update of %s = %v, want the offered 2.0.0", name, update)
		}
		if version := harness.String(update, "version"); version != "2.0.0" {
			t.Fatalf("target version of %s = %q, want %q", name, version, "2.0.0")
		}
	}

	// The executable path: the confirmed upgrade settles, the downstream object
	// carries the target, and the page reports the settled phase and result with
	// no outstanding update (APPSTORE-C-79, KOSD-C-33).
	upgrade(t, cluster, shell, token, openApp, openEntry, map[string]any{"mode": "two"})
	if version := downstreamVersion(t, cluster, openApp); version != "2.0.0" {
		t.Fatalf("downstream version = %q, want the upgraded %q", version, "2.0.0")
	}
	settled := map[string]any{}
	for _, application := range support.Installed(t, shell, token) {
		if harness.String(application, "name") == openApp {
			settled = application
		}
	}
	if phase := harness.String(settled, "phase"); phase != app.PhaseReady {
		t.Fatalf("served phase = %q, want the settled %q", phase, app.PhaseReady)
	}
	if update := updateOf(t, shell, token, openApp); update["available"] != false {
		t.Fatalf("update = %v, want none once the target is applied", update)
	}
	if conditions, _ := settled["conditions"].([]any); len(conditions) == 0 {
		t.Fatalf("application = %v, want the conditions the object carries", settled)
	}

	// The blocked path: the sensitive value the application stores is served
	// masked, so the page cannot rebuild a submission from it. The page carries
	// the target version but no value and no separate confirmation entry
	// (APPSTORE-C-81).
	status, body := shell.Call(t, http.MethodGet, "/api/v1/resources/Application/"+guardApp+"?namespace="+harness.Namespace, nil, token)
	if status != http.StatusOK {
		t.Fatalf("read the guarded application = %d %v", status, body)
	}
	if value := harness.String(body, "object", "spec", "config", "token"); value != "***" {
		t.Fatalf("token = %q, want the mask that says it is set", value)
	}
	// The window's upgrade path reads this whole resource before it submits, so
	// no part of the response may carry the stored value: the mask has to hold
	// for the applied config as well as the spec (KOSD-C-14, APPSTORE-C-81).
	status, raw, err := shell.Accounts.HTTP.Raw(http.MethodGet,
		"/api/v1/resources/Application/"+guardApp+"?namespace="+harness.Namespace, nil, harness.Bearer(token))
	if err != nil || status != http.StatusOK {
		t.Fatalf("read the raw guarded application = %d %s (%v)", status, raw, err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatalf("the full application read carried the sensitive value: %s", raw)
	}
	if update := updateOf(t, shell, token, guardApp); update["available"] != true {
		t.Fatalf("update = %v, want the blocked target still visible", update)
	}
	pageRead := map[string]any{}
	if status, pageRead = shell.Call(t, http.MethodGet, "/api/v1/pages/"+appcenter.PageID, nil, token); status != http.StatusOK {
		t.Fatalf("read the app-center page = %d %v", status, pageRead)
	}
	encoded, err := json.Marshal(pageRead)
	if err != nil {
		t.Fatalf("encode the page read: %v", err)
	}
	if containsSecret(string(encoded)) {
		t.Fatalf("the page read carried the sensitive value: %s", encoded)
	}
	for _, action := range pageActions(t, pageRead) {
		if id := harness.String(action, "id"); id == "bypass" || id == "force" {
			t.Fatalf("the page declares a bypass entry: %v", action)
		}
	}

	// A read-only account cannot submit the change: the control plane refuses
	// the write and the application stays where it was (KOSD-C-59,
	// APPSTORE-AC-81).
	guest := shell.Account(t, token, guestName, guestPass, write.RoleGuest)
	method, path := harness.PageAction(t, appcenter.Page(), appcenter.UpgradeAction, openApp, harness.Namespace)
	refused := harness.ApplicationManifest(openApp, harness.Namespace, openEntry, targetNamespace, map[string]any{"mode": "three"}, nil)
	refused["metadata"] = map[string]any{
		"name":            openApp,
		"namespace":       harness.Namespace,
		"resourceVersion": cluster.Get(t, "v1beta1", "Application", openApp).GetResourceVersion(),
	}
	if status, answer := shell.Call(t, method, path+"/"+openApp+"?namespace="+harness.Namespace, refused, guest); status != http.StatusForbidden {
		t.Fatalf("guest upgrade = %d %v, want 403", status, answer)
	}
	if version := downstreamVersion(t, cluster, openApp); version != "2.0.0" {
		t.Fatalf("downstream version = %q, want the refused write to leave %q", version, "2.0.0")
	}
}

// pageActions returns the page's actions as the session receives them.
func pageActions(t *testing.T, served map[string]any) []map[string]any {
	t.Helper()
	listed, _ := served["actions"].([]any)
	actions := make([]map[string]any, 0, len(listed))
	for _, raw := range listed {
		action, _ := raw.(map[string]any)
		actions = append(actions, action)
	}
	return actions
}

// containsSecret reports whether a rendered value carries the fixture's
// sensitive parameter.
func containsSecret(value string) bool {
	return strings.Contains(value, secret)
}
