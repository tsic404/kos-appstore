package declaration_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	sdk "github.com/tsic404/kos-sdk/extension"
	"github.com/tsic404/kos-sdk/manifest"
	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/pkg/extension"

	"github.com/tsic404/kos-appstore/appcenter"
	"github.com/tsic404/kos-appstore/catalogue"
	"github.com/tsic404/kos-appstore/declaration"
)

// TestDeclarationLoadsWithTheServedFramework checks the declaration the control
// plane loads: it declares only contributions the framework accepts, and its
// target range admits the framework version the host serves (KOSD-C-16,
// KOSD-C-18).
func TestDeclarationLoadsWithTheServedFramework(t *testing.T) {
	declared, err := declaration.Declaration()
	if err != nil {
		t.Fatalf("build the declaration: %v", err)
	}
	if declared.Identifier != declaration.Identifier || declared.Version != declaration.Version {
		t.Fatalf("declaration = %s@%s, want %s@%s",
			declared.Identifier, declared.Version, declaration.Identifier, declaration.Version)
	}
	loaded, err := declared.Load()
	if err != nil {
		t.Fatalf("load the declaration: %v", err)
	}
	if len(loaded.Problems) > 0 {
		t.Fatalf("the declaration has contribution problems: %+v", loaded.Problems)
	}
	if len(loaded.Contributions.CatalogueSources) != 1 || len(loaded.Contributions.Pages) != 1 {
		t.Fatalf("contributions = %+v, want one catalogue source and one page", loaded.Contributions)
	}
	constraint, err := extension.ParseConstraint(declaration.FrameworkVersion)
	if err != nil {
		t.Fatalf("parse the target framework range: %v", err)
	}
	// The page actions carry requiredRoles, so KOSD-C-16 requires a range that
	// leaves the 1.1 projection out and admits the 1.2 one.
	if !constraint.Allows(extension.FrameworkVersionPageActions) {
		t.Fatalf("the target range %q does not admit the page-action framework version %q",
			declaration.FrameworkVersion, extension.FrameworkVersionPageActions)
	}
	if constraint.Allows("1.1") {
		t.Fatalf("the target range %q still admits the 1.1 projection, which has no requiredRoles",
			declaration.FrameworkVersion)
	}
}

// TestManifestValidates checks the packed declaration through the SDK: the field
// set is the one KOSD-C-18 fixes, the window app satisfies KOSD-C-73, and the
// extension declares no write scope (the app center reads and delegates writes
// to the control plane).
func TestManifestValidates(t *testing.T) {
	document, err := declaration.ManifestDocument()
	if err != nil {
		t.Fatalf("build the manifest document: %v", err)
	}
	checked := manifest.ValidateExtensionManifest(document)
	if !checked.OK() {
		t.Fatalf("manifest is invalid: %v", checked.Issues)
	}
	declared := checked.Manifest
	if declared.Identifier != declaration.Identifier || declared.Version != declaration.Version {
		t.Fatalf("manifest = %s@%s, want %s@%s",
			declared.Identifier, declared.Version, declaration.Identifier, declaration.Version)
	}
	if declared.FrameworkVersion != declaration.FrameworkVersion {
		t.Fatalf("frameworkVersion = %q, want %q", declared.FrameworkVersion, declaration.FrameworkVersion)
	}
	if len(declared.Contributions.CatalogueSources) != 1 || len(declared.Contributions.Pages) != 1 {
		t.Fatalf("contributions = %+v, want one catalogue source and one page", declared.Contributions)
	}
	if len(declared.Contributions.Apps) != 1 {
		t.Fatalf("apps = %+v, want the app-center window", declared.Contributions.Apps)
	}
	if window := declared.Contributions.Apps[0]; window.ID == "" || window.Entry == "" {
		t.Fatalf("app = %+v, want an identified window with an entry", window)
	}
	wantKinds := []sdk.GroupKind{{Kind: "Application"}, {Kind: "ApplicationDefinition"}}
	if len(declared.Permissions) != 2 {
		t.Fatalf("permissions = %+v, want the page and the catalogue source", declared.Permissions)
	}
	for index, permission := range declared.Permissions {
		if permission.RequiredRole != string(manifest.RoleGuest) {
			t.Errorf("permissions[%d].requiredRole = %q, want %q",
				index, permission.RequiredRole, manifest.RoleGuest)
		}
		if len(permission.ReadScope.Groups) != 1 || permission.ReadScope.Groups[0] != api.Group {
			t.Errorf("permissions[%d].readScope.groups = %v, want [%s]",
				index, permission.ReadScope.Groups, api.Group)
		}
		if !slices.Equal(permission.ReadScope.Kinds, wantKinds) {
			t.Errorf("permissions[%d].readScope.kinds = %v, want %v",
				index, permission.ReadScope.Kinds, wantKinds)
		}
		if permission.ObjectWriters != nil {
			t.Errorf("permissions[%d].objectWriters = %v, want none: the app center holds no cluster credential",
				index, permission.ObjectWriters)
		}
	}
	wantContributions := []string{appcenter.PageID, catalogue.SourceID}
	for index, contribution := range wantContributions {
		if declared.Permissions[index].Contribution != contribution {
			t.Errorf("permissions[%d].contribution = %q, want %q",
				index, declared.Permissions[index].Contribution, contribution)
		}
	}
	wantRetention := []string{"catalogueSources", "pages", "apps"}
	if len(declared.Retention) != len(wantRetention) {
		t.Fatalf("retention = %+v, want %v", declared.Retention, wantRetention)
	}
	for index, class := range wantRetention {
		if entry := declared.Retention[index]; entry.Resource != class || entry.Keep {
			t.Errorf("retention[%d] = %+v, want %s kept=%t", index, entry, class, false)
		}
	}
}

// TestBothProjectionsCarryTheSameEntries checks that the manifest and the host
// declaration are generated from one product surface: the entries the package
// ships are the entries the control plane offers.
func TestBothProjectionsCarryTheSameEntries(t *testing.T) {
	declared, err := declaration.Declaration()
	if err != nil {
		t.Fatalf("build the declaration: %v", err)
	}
	document, err := declaration.ManifestDocument()
	if err != nil {
		t.Fatalf("build the manifest document: %v", err)
	}
	host, err := hosted(declared.Contributions.CatalogueSources[0].Entries)
	if err != nil {
		t.Fatalf("read the host entries: %v", err)
	}
	sources, _ := document["contributions"].(map[string]any)["catalogueSources"].([]any)
	if len(sources) != 1 {
		t.Fatalf("packed catalogue sources = %v, want one", sources)
	}
	packed, err := hosted(sources[0].(map[string]any)["entries"])
	if err != nil {
		t.Fatalf("read the packed entries: %v", err)
	}
	if !reflect.DeepEqual(host, packed) {
		t.Fatalf("the package offers different entries than the declaration:\nhost: %v\npacked: %v", host, packed)
	}
}

// hosted decodes one projection's entries into the JSON values they render.
func hosted(value any) (any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}
