// Package installflow verifies the catalogue-to-install-result path of
// APPSTORE-AC-80: a search that matches nothing is distinguishable from an
// unreadable source, the readable entries stay beside the refused ones, a
// missing-dependency entry offers no install confirmation, and a compatible
// entry installs through parameters, preflight and confirmation into an
// application the installed list carries. The preflight repeats no sensitive
// parameter value (APPSTORE-AC-80, APPSTORE-C-31, APPSTORE-C-76, APPSTORE-C-82,
// APPSTORE-TC-171).
package installflow

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/extension"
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
	// compatible installs; gpu lacks the capability it declares; torn is a
	// package whose content no longer matches its digest.
	compatible = "wiki"
	gpu        = "gpu"
	torn       = "torn"
	absent     = "acceptance.absent"
	appName    = "notes"
	// targetNamespace is where the package renders.
	targetNamespace = "apps"
	// planPath is the framework plan request the confirmation preview reads
	// (KOSD-C-62).
	planPath = "/api/v1/plan-requests"
	// secret is distinctive enough that a substring match is decisive.
	secret = "nrvhqk-cwvjfw-6z3n8y-9t1b"
)

// template renders the ConfigMap the package writes.
const template = `apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Name }}
  namespace: {{ .Namespace }}
data:
  mode: "{{ .Config.mode }}"
`

// definition builds one valid definition pinned to its content digest.
func definition(t *testing.T, requires []v1beta1.CapabilityRequirement) v1beta1.ApplicationDefinitionSpec {
	t.Helper()
	declared := v1beta1.ApplicationDefinitionSpec{
		Package:  v1beta1.PackageIdentity{Version: "1.0.0"},
		Template: template,
		Requires: requires,
		Config: []v1beta1.ConfigField{
			{Name: "mode", Type: app.TypeString, Required: true},
			{Name: "token", Type: app.TypeString, Sensitive: true},
		},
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

// brokenDefinition has a digest that no longer matches its content.
func brokenDefinition(t *testing.T) v1beta1.ApplicationDefinitionSpec {
	t.Helper()
	declared := definition(t, nil)
	declared.Template += "# changed after the digest was pinned\n"
	if err := app.ValidateDefinition(declared); err == nil {
		t.Fatal("the tampered definition still validates; the case needs an unreadable package")
	}
	return declared
}

// oneDeclaration offers the three entries under one source.
func oneDeclaration(t *testing.T) extension.Declaration {
	t.Helper()
	return extension.Declaration{
		Identifier: sourceID,
		Version:    "1.0.0",
		Contributions: extension.Contributions{
			CatalogueSources: []extension.CatalogueSource{{
				ID:   sourceID,
				Sync: "pull",
				Entries: []extension.CatalogueEntry{
					{ID: compatible, Display: extension.CatalogueDisplay{Name: "Wiki"}, Definition: definition(t, nil)},
					{ID: gpu, Display: extension.CatalogueDisplay{Name: "GPU"}, Definition: definition(t,
						[]v1beta1.CapabilityRequirement{{Name: absent, Version: "v1"}})},
					{ID: torn, Display: extension.CatalogueDisplay{Name: "Torn"}, Definition: brokenDefinition(t)},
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

// rendered encodes one served value for substring assertions.
func rendered(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode the served value: %v", err)
	}
	return string(raw)
}

// TestInstallFlow__walksFromCatalogueDetailToTheInstalledList reads the three catalogue states,
// installs the compatible entry through preflight and confirmation, and reads
// the result back from the installed list (APPSTORE-AC-80, APPSTORE-TC-171).
func TestInstallFlow__walksFromCatalogueDetailToTheInstalledList(t *testing.T) {
	cluster := harness.Start(t)
	cluster.EnsureNamespace(t, targetNamespace)
	cluster.EnsureNamespace(t, api.SystemNamespace)

	configure, bind := support.Router(cluster, nil)
	shell := cluster.StartShell(t, configure)
	token := shell.SignInOwner(t, ownerName, ownerPass)
	bind(shell)
	artifacts := extension.MemoryArtifacts{}
	shell.Use(cluster.InstallPackageWith(t, component, shipped(t), artifacts, shell.Retention()))
	shell.Use(cluster.InstallPackageWith(t, sourceID, oneDeclaration(t), artifacts, shell.Retention()))
	shell.SyncCatalogue(t)

	// The readable entry stays next to the refused ones: a missing dependency
	// and an unreadable package are different refusals, and neither hides the
	// entry it rejected (APPSTORE-C-31).
	offers := support.Entries(t, shell, token)
	byID := map[string]map[string]any{}
	for _, offer := range offers {
		if harness.String(offer, "source") != sourceID {
			continue
		}
		byID[harness.String(offer, "id")] = offer
	}
	if len(byID) != 3 {
		t.Fatalf("entries from %s = %v, want the three offered entries", sourceID, byID)
	}
	if installable, _ := byID[compatible]["installable"].(bool); !installable {
		t.Fatalf("compatible entry = %v, want installable", byID[compatible])
	}
	missing := byID[gpu]
	if installable, _ := missing["installable"].(bool); installable {
		t.Fatalf("missing-dependency entry = %v, want not installable", missing)
	}
	if listed, _ := missing["missing"].([]any); len(listed) != 1 || listed[0] != absent {
		t.Fatalf("missing = %v, want %q listed", missing["missing"], absent)
	}
	if reason := harness.String(missing, "reason"); !strings.Contains(reason, absent) {
		t.Fatalf("reason = %q, want the missing capability named", reason)
	}
	unreadable := byID[torn]
	if installable, _ := unreadable["installable"].(bool); installable {
		t.Fatalf("unreadable entry = %v, want not installable", unreadable)
	}
	if reason := harness.String(unreadable, "reason"); !strings.Contains(reason, "摘要") {
		t.Fatalf("reason = %q, want the unreadable package named", reason)
	}
	if source := harness.String(unreadable, "source"); source != sourceID {
		t.Fatalf("unreadable entry source = %q, want %q so the source stays pointable", source, sourceID)
	}

	// The form is generated from the target structure, and the sensitive field
	// carries only its mark: no value and no default reaches the entry.
	fields, _ := byID[compatible]["config"].([]any)
	var tokenField map[string]any
	for _, raw := range fields {
		field, _ := raw.(map[string]any)
		if harness.String(field, "name") == "token" {
			tokenField = field
		}
	}
	if tokenField == nil {
		t.Fatalf("compatible entry config = %v, want the sensitive field", byID[compatible]["config"])
	}
	if sensitive, _ := tokenField["sensitive"].(bool); !sensitive {
		t.Fatalf("token field = %v, want the sensitive mark", tokenField)
	}
	for _, key := range []string{"value", "default"} {
		if _, carried := tokenField[key]; carried {
			t.Fatalf("token field = %v, want no %s", tokenField, key)
		}
	}

	// A missing-dependency entry offers no confirmation: the write path refuses
	// it before any object is created (APPSTORE-C-82).
	method, path := harness.PageAction(t, appcenter.Page(), appcenter.InstallAction, appName, harness.Namespace)
	refused := harness.ApplicationManifest("gpu-app", harness.Namespace, gpu, targetNamespace, map[string]any{"mode": "dev"}, nil)
	status, body := shell.Call(t, method, path+"?namespace="+harness.Namespace, refused, token)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("install the missing-dependency entry = %d %v, want 422", status, body)
	}
	if code := harness.String(body, "error", "code"); code != "capability_missing" {
		t.Fatalf("code = %q, want capability_missing", code)
	}

	// The plan request is the confirmation preview; it writes nothing and does
	// not repeat the sensitive value the operator typed (KOSD-C-62).
	manifest := harness.ApplicationManifest(appName, harness.Namespace, compatible, targetNamespace,
		map[string]any{"mode": "prod", "token": secret}, nil)
	status, plan := shell.Call(t, http.MethodPost, planPath, map[string]any{"objects": []any{manifest}}, token)
	if status != http.StatusOK {
		t.Fatalf("plan the install = %d %v", status, plan)
	}
	if strings.Contains(rendered(t, plan), secret) {
		t.Fatalf("the plan response repeated the sensitive value: %v", plan)
	}
	status, body = shell.Call(t, http.MethodGet, "/api/v1/resources/Application?namespace="+harness.Namespace, nil, token)
	if status != http.StatusOK {
		t.Fatalf("list applications after the plan = %d %v", status, body)
	}
	if items := harness.Items(t, body); len(items) != 0 {
		t.Fatalf("applications after the plan = %v, want none: the preview writes nothing", items)
	}

	// Confirming the preview installs the entry; the accepted write and the
	// completed phase are separate observations (APPSTORE-C-76, KOSD-C-33).
	status, accepted := shell.Call(t, method, path+"?namespace="+harness.Namespace, manifest, token)
	if status != http.StatusAccepted {
		t.Fatalf("install the compatible entry = %d %v", status, accepted)
	}
	controller := cluster.ApplicationController(t, app.Options{})
	if phase := cluster.SettleApplication(t, controller, appName, 5); phase != app.PhaseReady {
		t.Fatalf("phase = %q, want %q after the install", phase, app.PhaseReady)
	}
	installed := support.Installed(t, shell, token)
	if len(installed) != 1 {
		t.Fatalf("installed applications = %v, want the new application", installed)
	}
	if name := harness.String(installed[0], "name"); name != appName {
		t.Fatalf("installed application = %q, want %q", name, appName)
	}
	if phase := harness.String(installed[0], "phase"); phase != app.PhaseReady {
		t.Fatalf("installed phase = %q, want %q", phase, app.PhaseReady)
	}

	// The application the confirmation created renders the submitted target
	// config; the sensitive value is stored but never served back.
	configMap, err := cluster.Kube.CoreV1().ConfigMaps(targetNamespace).Get(context.Background(), appName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read the downstream ConfigMap: %v", err)
	}
	if mode := configMap.Data["mode"]; mode != "prod" {
		t.Fatalf("downstream mode = %q, want the confirmed %q", mode, "prod")
	}
	status, listing := shell.Call(t, http.MethodGet, "/api/v1/resources/Application?namespace="+harness.Namespace, nil, token)
	if status != http.StatusOK {
		t.Fatalf("read the installed application = %d %v", status, listing)
	}
	items := harness.Items(t, listing)
	if len(items) != 1 {
		t.Fatalf("applications = %v, want the one installed application", items)
	}
	if mask := harness.String(items[0], "object", "spec", "config", "token"); mask != "***" {
		t.Fatalf("token = %q, want the mask that says it is set", mask)
	}
}
