// Package appcenter declares the app-center surface the package contributes:
// the console session page with the catalogue reads and the program-management
// write entries (APPSTORE-C-31, APPSTORE-C-84), the read-only iframe window
// application that shows only what its application token may read
// (APPSTORE-C-86, KOSD-C-73), and the readings that resolve the page's items.
package appcenter

import (
	"net/http"

	"github.com/tsic404/kos-sdk/manifest"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/write"
)

// The page and the write entries it offers (APPSTORE-C-31).
const (
	// Identifier is the package identity. Page item references start with it, so
	// the shell's page router dispatches each item to this product's reader
	// (KOSD-C-22, KOSD-C-53); the panel serves several products side by side.
	Identifier = "kos-appstore"
	// PageID names the app-center page.
	PageID = "app-center"
	// InstallAction, UpgradeAction, RollbackAction and UninstallAction are the
	// page's write entries. Rollback and uninstall are the per-instance actions
	// C-84 adds; the install and upgrade entries stay the catalogue's write paths.
	InstallAction   = "install"
	UpgradeAction   = "upgrade"
	RollbackAction  = "rollback"
	UninstallAction = "uninstall"
	// EntriesItem and UpgradesItem are the catalogue reads the page shows;
	// InstalledItem is the installed-application list the upgrade entry acts on.
	EntriesItem   = "entries"
	InstalledItem = "installed"
	UpgradesItem  = "upgrades"
	// EntriesRef, InstalledRef and UpgradesRef are the reads the items resolve.
	EntriesRef   = Identifier + "/entries"
	InstalledRef = Identifier + "/installed"
	UpgradesRef  = Identifier + "/upgrades"
	// ApplicationPath is the control-plane write installing, upgrading and
	// uninstalling one application.
	ApplicationPath = "/api/v1/resources/Application"
	// ActionRequestPath is the control-plane action request the rollback
	// confirmation travels through (KOSD-C-120).
	ActionRequestPath = "/api/v1/action-requests"
)

// The window application the package contributes (KOSD-C-73).
const (
	// AppID is the application identity, unique inside the installed extension.
	AppID = "app-center"
	// AppName is the name the launcher and the dock show.
	AppName = "应用中心"
	// AppOrigin is the application's own HTTPS origin; the package serves its
	// assets there and shares it with neither the console nor another app.
	AppOrigin = "https://app-center.kos.tsic.top/"
	// AppEntry is the HTTPS address of the window document on that origin. The
	// asset distributor addresses one concrete package asset, not a directory
	// index, so the manifest entry names assets/index.html (KOSD-C-73).
	AppEntry = AppOrigin + "assets/index.html"
	// IconAsset is the package asset the launcher renders.
	IconAsset = "assets/icon.svg"
)

// Page returns the app-center console session page (APPSTORE-C-31): the
// catalogue entries with the install entry, the installed applications with the
// upgrade entry, and the upgrade paths. Program management (update, rollback
// and uninstall) is carried by this console session page, not by the read-only
// iframe window (APPSTORE-C-84, APPSTORE-C-86). The install parameters are not
// a fixed item: the config structure travels inside each entry, and the page
// read lays the form fields out from it (KOSD-C-32). The page admits every
// signed-in role, because which applications appear is the application's
// visibility, not the reader's role (KOSD-C-59, KOSD-F-8); the per-row writer
// judgement and the links are judged for the session and the instance
// (APPSTORE-C-84), and every write is enforced by the control plane.
func Page() extension.Page {
	return extension.Page{
		ID:       PageID,
		Title:    "应用中心",
		Location: "panel",
		// Empty admits every signed-in role (KOSD-C-59).
		RequiredRole: "",
		Items: []extension.PageItem{
			{ID: EntriesItem, Label: "可安装应用", Source: extension.PageSourceComputed, Reference: EntriesRef, Action: InstallAction},
			{ID: InstalledItem, Label: "已安装应用", Source: extension.PageSourceComputed, Reference: InstalledRef, Action: UpgradeAction},
			{ID: UpgradesItem, Label: "可升级应用", Source: extension.PageSourceComputed, Reference: UpgradesRef, Action: UpgradeAction},
		},
		Actions: []extension.Action{
			// C-84 fixes the exact role set of all four entries: the page stays
			// readable by every signed-in role, while only Owner and Member are
			// admitted to write (KOSD-C-18, KOSD-C-53).
			{ID: InstallAction, Method: http.MethodPost, Path: ApplicationPath,
				RequiredRoles: extension.ActionRoles(write.RoleOwner, write.RoleMember)},
			// The three instance operations are writes the session submits
			// through its own authorization: the row-wise judgement keeps the
			// entry off a row the session may not write (KOSD-C-53,
			// APPSTORE-C-84).
			{ID: UpgradeAction, Method: http.MethodPut, Path: ApplicationPath,
				RequiredRoles: extension.ActionRoles(write.RoleOwner, write.RoleMember)},
			{ID: RollbackAction, Method: http.MethodPost, Path: ActionRequestPath,
				RequiredRoles: extension.ActionRoles(write.RoleOwner, write.RoleMember)},
			{ID: UninstallAction, Method: http.MethodDelete, Path: ApplicationPath,
				RequiredRoles: extension.ActionRoles(write.RoleOwner, write.RoleMember)},
		},
	}
}

// App returns the read-only iframe window application declaration
// (APPSTORE-C-86, KOSD-C-73). It is UI-only: no backend, no deep links and no
// permissions, so the window reads the control-plane API with its own app
// token and nothing else; it renders no write control or console page link and
// shows the fixed guidance to manage programs on the console session page.
// version is the package version the application ships with.
func App(version string) manifest.AppManifest {
	return manifest.AppManifest{
		ID:      AppID,
		Name:    AppName,
		Version: version,
		Icon:    IconAsset,
		Entry:   AppEntry,
		Window: manifest.AppWindow{
			Width:        1120,
			Height:       760,
			MinWidth:     880,
			MinHeight:    600,
			Resizable:    true,
			Mode:         "single",
			DefaultState: "normal",
		},
		Permissions: []manifest.Permission{},
	}
}
