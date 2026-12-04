// Package declaration builds the package declaration of the appstore and its
// two projections: the manifest the packer validates (KOSD-C-18, SDK-C-3) and
// the declaration the control plane loads today. Both carry the same product
// data: the catalogue source that offers the shipped applications and the
// app-center page; the manifest additionally declares the window application
// (KOSD-C-73).
package declaration

import (
	"encoding/json"
	"fmt"

	sdk "github.com/tsic404/kos-sdk/extension"
	"github.com/tsic404/kos-sdk/manifest"
	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/write"

	"github.com/tsic404/kos-appstore/appcenter"
	"github.com/tsic404/kos-appstore/catalogue"
)

// The package identity (KOSD-C-17).
const (
	// Identifier is the package identity across versions. The page items route
	// by the same identity, so the shell reaches this product's reader (KOSD-C-22).
	Identifier = appcenter.Identifier
	// Version is the package version.
	Version = "1.0.0"
	// FrameworkVersion is the framework range the package targets (KOSD-C-16).
	FrameworkVersion = ">=1.1 <2.0"
)

// Declaration returns the declaration the control plane loads (KOSD-C-18): the
// catalogue source and the app-center page. The contributions carry exactly the
// content the package ships, so an install writes what the digest covers
// (APPSTORE-C-24, APPSTORE-C-31).
func Declaration() (extension.Declaration, error) {
	source, err := catalogue.Source()
	if err != nil {
		return extension.Declaration{}, err
	}
	return extension.Declaration{
		Identifier:       Identifier,
		Version:          Version,
		FrameworkVersion: FrameworkVersion,
		Contributions: extension.Contributions{
			CatalogueSources: []extension.CatalogueSource{source},
			Pages:            []extension.Page{appcenter.Page()},
		},
		Permissions: []extension.Permission{
			// The page admits every signed-in role: the application's visibility,
			// not the reader's role, decides which applications it lists
			// (APPSTORE-C-78, KOSD-C-59).
			{Contribution: appcenter.PageID, ReadScope: readScope(), RequiredRole: string(write.RoleGuest)},
			{Contribution: catalogue.SourceID, ReadScope: readScope()},
		},
	}, nil
}

// Manifest returns the package declaration: the same contributions plus the
// app-center window application (KOSD-C-18, KOSD-C-73). It is UI-only, so it
// declares no write scope, no object class and no component configuration.
func Manifest() (manifest.ExtensionManifest, error) {
	source, err := catalogue.Source()
	if err != nil {
		return manifest.ExtensionManifest{}, err
	}
	sourceDocument, err := document(source)
	if err != nil {
		return manifest.ExtensionManifest{}, fmt.Errorf("render the catalogue source: %w", err)
	}
	pageDocument, err := document(appcenter.Page())
	if err != nil {
		return manifest.ExtensionManifest{}, fmt.Errorf("render the app-center page: %w", err)
	}
	return manifest.ExtensionManifest{
		Identifier:       Identifier,
		Version:          Version,
		FrameworkVersion: FrameworkVersion,
		Contributions: manifest.Contributions{
			CatalogueSources: []map[string]any{sourceDocument},
			Pages:            []map[string]any{pageDocument},
			Apps:             []manifest.AppManifest{appcenter.App(Version)},
		},
		// The app center holds no framework dependency of its own: its target
		// range is the top-level frameworkVersion (KOSD-C-18).
		Dependencies: manifest.Dependencies{},
		Permissions: []manifest.ExtensionPermission{
			// The page admits every signed-in role: the application's visibility,
			// not the reader's role, decides which applications it lists
			// (APPSTORE-C-78, KOSD-C-59).
			{Contribution: appcenter.PageID, ReadScope: manifestReadScope(), RequiredRole: string(manifest.RoleGuest)},
			{Contribution: catalogue.SourceID, ReadScope: manifestReadScope(), RequiredRole: string(manifest.RoleGuest)},
		},
		// No contribution declares a configurable property or a condition, so
		// both structures are empty rather than filled with defaults.
		Configuration: manifest.Configuration{
			Schema:     map[string]any{},
			Conditions: []string{},
		},
		Retention: []manifest.Retention{
			// The catalogue and the page hold no data of their own; uninstall
			// removes them and leaves nothing to keep (KOSD-C-29).
			{Resource: "catalogueSources", Keep: false},
			{Resource: "pages", Keep: false},
			{Resource: "apps", Keep: false},
		},
	}, nil
}

// ManifestDocument returns the manifest as the JSON document the packer
// validates (SDK-C-3). The packer reads a decoded document, and the SDK's
// contribution classes other than object classes, controllers and apps carry
// author payloads, so both projections are generated from the same typed
// product data.
func ManifestDocument() (map[string]any, error) {
	declared, err := Manifest()
	if err != nil {
		return nil, err
	}
	return document(declared)
}

// document renders one value as the decoded JSON document a manifest carries.
func document(value any) (map[string]any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

// readScope is what the app center reads: the definitions the catalogue lists
// and the applications the upgrade paths name (KOSD-C-12).
func readScope() extension.ReadScope {
	return extension.ReadScope{
		Groups: []string{api.Group},
		Kinds: []extension.GroupKind{
			{Kind: "Application"},
			{Kind: "ApplicationDefinition"},
		},
	}
}

// manifestReadScope renders the read scope the packed manifest declares
// (KOSD-C-18): the same API groups and kinds as the host declaration.
func manifestReadScope() manifest.ReadScope {
	return manifest.ReadScope{
		Groups: []string{api.Group},
		Kinds: []sdk.GroupKind{
			{Kind: "Application"},
			{Kind: "ApplicationDefinition"},
		},
	}
}
