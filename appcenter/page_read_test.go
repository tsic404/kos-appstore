package appcenter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages"
	"github.com/tsic404/kosd/pkg/write"
)

// centeredDeclarations is the page shell's declaration seam over the one
// app-center page this test reads.
type centeredDeclarations struct{ page extension.Page }

// Pages returns the declared page.
func (d centeredDeclarations) Pages() []extension.Page { return []extension.Page{d.page} }

// PageFor resolves the declared page for one role.
func (d centeredDeclarations) PageFor(id string, role write.Role) (extension.Page, bool) {
	if id != d.page.ID || !d.page.Allows(role) {
		return extension.Page{}, false
	}
	return d.page, true
}

// TestPageRead__rowsCarryTheModificationEntryOnlyForWritableInstances covers
// KOSD-C-53 and APPSTORE-C-84 through the real page shell: the installed item is
// row-wise, a Guest row carries the read-only reason and no entry, an Owner row
// carries the upgrade entry, and the page offers the rollback and uninstall
// actions with their control-plane paths.
func TestPageRead__rowsCarryTheModificationEntryOnlyForWritableInstances(t *testing.T) {
	shared := v1beta1.Application{}
	shared.Namespace = "apps"
	shared.Name = "shared"
	shared.Spec.Owner = "bob"
	shared.Spec.DefinitionRef = "web"
	shared.Spec.Visibility.AllowGuests = true
	shared.Status.Phase = "Ready"

	reader := installedReader(t, projectionClient(t, applicationObject(t, shared)),
		extension.CatalogueEntry{
			ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
			Definition: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:web"},
			},
		})
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	service := pages.New(centeredDeclarations{page: Page()}, pages.Config{
		Readings: reader,
		Now:      func() time.Time { return now },
	})

	guest, failure := service.Read(context.Background(), identity.Session{Username: "visitor", Role: write.RoleGuest}, PageID)
	if failure != nil {
		t.Fatalf("read the app-center page as a guest: %v", failure)
	}
	guestInstalled := itemNamed(t, guest, InstalledItem)
	if !guestInstalled.RowWise || len(guestInstalled.Rows) != 1 {
		t.Fatalf("guest installed item = %+v, want one row-wise instance row", guestInstalled)
	}
	if guestInstalled.Rows[0].Writable || guestInstalled.Rows[0].Entry != nil {
		t.Fatalf("guest row = %+v, want no modification entry", guestInstalled.Rows[0])
	}
	if guestInstalled.Rows[0].Reason == "" {
		t.Fatalf("guest row = %+v, want the read-only reason", guestInstalled.Rows[0])
	}
	if value, ok := guestInstalled.Rows[0].Value.(installedApplication); !ok || value.Links != nil {
		t.Fatalf("guest row value = %+v, want no per-instance links", guestInstalled.Rows[0].Value)
	}
	guestEncoded, err := json.Marshal(guestInstalled)
	if err != nil {
		t.Fatalf("marshal the guest item: %v", err)
	}
	if strings.Contains(string(guestEncoded), `"links"`) {
		t.Fatalf("guest item carries a links key: %s", guestEncoded)
	}

	owner, failure := service.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner}, PageID)
	if failure != nil {
		t.Fatalf("read the app-center page as the owner: %v", failure)
	}
	ownerInstalled := itemNamed(t, owner, InstalledItem)
	if !ownerInstalled.RowWise || len(ownerInstalled.Rows) != 1 {
		t.Fatalf("owner installed item = %+v, want one row-wise instance row", ownerInstalled)
	}
	row := ownerInstalled.Rows[0]
	if !row.Writable || row.Entry == nil || row.Entry.Path != ApplicationPath {
		t.Fatalf("owner row = %+v, want the upgrade entry", row)
	}
	if value, ok := row.Value.(installedApplication); !ok || value.Links == nil {
		t.Fatalf("owner row value = %+v, want the per-instance links", row.Value)
	}
	ownerEncoded, err := json.Marshal(ownerInstalled)
	if err != nil {
		t.Fatalf("marshal the owner item: %v", err)
	}
	if !strings.Contains(string(ownerEncoded), `"rollbackPreflight"`) {
		t.Fatalf("owner item lost its links: %s", ownerEncoded)
	}
	actions := map[string]pages.Action{}
	for _, action := range owner.Actions {
		actions[action.ID] = action
	}
	for id, path := range map[string]string{
		UpgradeAction:   ApplicationPath,
		RollbackAction:  ActionRequestPath,
		UninstallAction: ApplicationPath,
	} {
		action, found := actions[id]
		if !found || action.Entry.Path != path {
			t.Fatalf("%s action = %+v, want the entry %q", id, action, path)
		}
	}
}

// itemNamed returns one rendered page item by identity.
func itemNamed(t *testing.T, page pages.Page, id string) pages.Item {
	t.Helper()
	for _, item := range page.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("page %s carries no item %q", page.ID, id)
	return pages.Item{}
}

// TestPageRead__fourActionsAdmitOwnerAndMemberWhileGuestKeepsReadableRows covers
// APPSTORE-C-84 and KOSD-C-53 through the page shell: Owner and Member receive
// the four entries, while a Guest reads the page and the visible instance with
// no action, the role reason on the row and the no-writable-row reason on the
// item.
func TestPageRead__fourActionsAdmitOwnerAndMemberWhileGuestKeepsReadableRows(t *testing.T) {
	shared := v1beta1.Application{}
	shared.Namespace = "apps"
	shared.Name = "shared"
	shared.Spec.Owner = "alice"
	shared.Spec.DefinitionRef = "web"
	shared.Spec.Visibility.AllowGuests = true
	shared.Status.Phase = "Ready"

	reader := installedReader(t, projectionClient(t, applicationObject(t, shared)),
		extension.CatalogueEntry{
			ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
			Definition: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:web"},
			},
		})
	page := Page()
	// The loader marks a page carrying requiredRoles as the API 1.2 projection
	// (KOSD-C-18); this builds the declaration directly, so it sets the marker.
	page.Projection12 = true
	service := pages.New(centeredDeclarations{page: page}, pages.Config{
		Readings: reader,
		Now:      func() time.Time { return time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC) },
	})

	for name, session := range map[string]identity.Session{
		"owner":         {Username: "root", Role: write.RoleOwner},
		"owning member": {Username: "alice", Role: write.RoleMember},
	} {
		rendered, failure := service.Read(context.Background(), session, PageID)
		if failure != nil {
			t.Fatalf("%s read: %v", name, failure)
		}
		actions := map[string]pages.Action{}
		for _, action := range rendered.Actions {
			actions[action.ID] = action
		}
		for id := range map[string]string{
			InstallAction:   ApplicationPath,
			UpgradeAction:   ApplicationPath,
			RollbackAction:  ActionRequestPath,
			UninstallAction: ApplicationPath,
		} {
			if _, found := actions[id]; !found {
				t.Fatalf("%s actions = %+v, want %s", name, rendered.Actions, id)
			}
		}
	}

	guest, failure := service.Read(context.Background(), identity.Session{Username: "visitor", Role: write.RoleGuest}, PageID)
	if failure != nil {
		t.Fatalf("guest read: %v", failure)
	}
	if len(guest.Actions) != 0 {
		t.Fatalf("guest actions = %+v, want none", guest.Actions)
	}
	item := itemNamed(t, guest, InstalledItem)
	if !item.RowWise || len(item.Rows) != 1 {
		t.Fatalf("guest installed item = %+v, want one row-wise instance row", item)
	}
	row := item.Rows[0]
	if row.Writable || row.Entry != nil {
		t.Fatalf("guest row = %+v, want no modification entry", row)
	}
	if row.Reason != "该动作对当前角色没有修改入口" {
		t.Fatalf("guest row reason = %q, want the role reason", row.Reason)
	}
	if value, ok := row.Value.(installedApplication); !ok || value.Name != "shared" || value.Namespace != "apps" || value.Links != nil {
		t.Fatalf("guest row value = %+v, want the visible instance identity", row.Value)
	}
	if item.Reason != "该会话没有可写的行" {
		t.Fatalf("guest item reason = %q, want the no-writable-row reason", item.Reason)
	}
}

// TestPageRead__writableRowsCarryTheWholeLinkGroupAndReadOnlyRowsOmitIt covers
// APPSTORE-C-84's link group at the page boundary: Owner and owning Member rows
// carry all three per-instance reads, while a listed Member row keeps its
// identity, the target reason and no links key.
func TestPageRead__writableRowsCarryTheWholeLinkGroupAndReadOnlyRowsOmitIt(t *testing.T) {
	shared := v1beta1.Application{}
	shared.Namespace = "apps"
	shared.Name = "shared"
	shared.Spec.Owner = "alice"
	shared.Spec.DefinitionRef = "web"
	shared.Spec.Visibility.Members = []string{"carol"}
	shared.Spec.Visibility.AllowGuests = true
	shared.Status.Phase = "Ready"

	reader := installedReader(t, projectionClient(t, applicationObject(t, shared)),
		extension.CatalogueEntry{
			ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
			Definition: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:web"},
			},
		})
	page := Page()
	page.Projection12 = true
	service := pages.New(centeredDeclarations{page: page}, pages.Config{
		Readings: reader,
		Now:      func() time.Time { return time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC) },
	})

	cases := []struct {
		name     string
		session  identity.Session
		writable bool
		reason   string
	}{
		{"owner", identity.Session{Username: "root", Role: write.RoleOwner}, true, ""},
		{"owning member", identity.Session{Username: "alice", Role: write.RoleMember}, true, ""},
		{"listed member", identity.Session{Username: "carol", Role: write.RoleMember}, false, "当前会话无权修改该目标"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendered, failure := service.Read(context.Background(), tc.session, PageID)
			if failure != nil {
				t.Fatalf("read the page: %v", failure)
			}
			item := itemNamed(t, rendered, InstalledItem)
			if len(item.Rows) != 1 {
				t.Fatalf("rows = %+v, want the one visible instance", item.Rows)
			}
			row := item.Rows[0]
			if row.Writable != tc.writable || row.Reason != tc.reason {
				t.Fatalf("row = %+v, want writable %v reason %q", row, tc.writable, tc.reason)
			}
			value, ok := row.Value.(installedApplication)
			if !ok {
				t.Fatalf("row value = %T, want the rendered application", row.Value)
			}
			encoded, err := json.Marshal(item)
			if err != nil {
				t.Fatalf("marshal the item: %v", err)
			}
			if !tc.writable {
				if value.Links != nil || row.Entry != nil {
					t.Fatalf("read-only row = %+v, want no links and no entry", row)
				}
				if strings.Contains(string(encoded), `"links"`) {
					t.Fatalf("read-only item carries a links key: %s", encoded)
				}
				return
			}
			if value.Links == nil || row.Entry == nil {
				t.Fatalf("writable row = %+v, want the entry and the link group", row)
			}
			base := "/api/v1/instances/apps/shared"
			if value.Links.RollbackPreflight != base+"/rollback-preflight" ||
				value.Links.UninstallPreflight != base+"/uninstall-preflight" ||
				value.Links.Changes != base+"/changes" {
				t.Fatalf("links = %+v, want the whole group", value.Links)
			}
			for _, key := range []string{"rollbackPreflight", "uninstallPreflight", "changes"} {
				if !strings.Contains(string(encoded), key) {
					t.Fatalf("writable item lost %s: %s", key, encoded)
				}
			}
		})
	}
}

// TestPageRead__undecidableWriteRightIsNotAPermissionRefusal covers KOSD-C-53's
// three write states at the page boundary: when the write rule cannot read a
// target's ownership, the row says the right cannot be confirmed and carries no
// links, while the Owner read keeps writing.
func TestPageRead__undecidableWriteRightIsNotAPermissionRefusal(t *testing.T) {
	owned := v1beta1.Application{}
	owned.Namespace = "apps"
	owned.Name = "shared"
	owned.Spec.Owner = "alice"
	owned.Spec.DefinitionRef = "web"
	owned.Spec.Volumes = []string{"data"}
	owned.Status.Phase = "Ready"

	client := projectionClient(t, applicationObject(t, owned))
	client.PrependReactor("get", "volumes", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the cluster read failed")
	})
	reader := installedReader(t, client, extension.CatalogueEntry{
		ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
		Definition: v1beta1.ApplicationDefinitionSpec{
			Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:web"},
		},
	})
	page := Page()
	page.Projection12 = true
	service := pages.New(centeredDeclarations{page: page}, pages.Config{
		Readings: reader,
		Now:      func() time.Time { return time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC) },
	})

	member, failure := service.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember}, PageID)
	if failure != nil {
		t.Fatalf("member read: %v", failure)
	}
	memberItem := itemNamed(t, member, InstalledItem)
	memberRow := memberItem.Rows[0]
	if memberRow.Writable || memberRow.Entry != nil {
		t.Fatalf("member row = %+v, want a read-only row", memberRow)
	}
	if memberRow.Reason != "暂无法确认目标写权限" {
		t.Fatalf("member row reason = %q, want the undecidable reason", memberRow.Reason)
	}
	if value, ok := memberRow.Value.(installedApplication); !ok || value.Links != nil {
		t.Fatalf("member row value = %+v, want no links", memberRow.Value)
	}
	if memberItem.Reason != "该会话没有可写的行" {
		t.Fatalf("member item reason = %q, want the no-writable-row reason", memberItem.Reason)
	}

	owner, failure := service.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner}, PageID)
	if failure != nil {
		t.Fatalf("owner read: %v", failure)
	}
	ownerRow := itemNamed(t, owner, InstalledItem).Rows[0]
	if !ownerRow.Writable {
		t.Fatalf("owner row = %+v, want the Owner's settled write right", ownerRow)
	}
}

// TestPageRead__linkGroupFollowsTheAdmittedInstanceActions covers KOSD-C-53's
// admitted-action seam: a Member row the page no longer admits to rollback
// carries no link group at all, while the Owner read keeps the whole group.
func TestPageRead__linkGroupFollowsTheAdmittedInstanceActions(t *testing.T) {
	owned := v1beta1.Application{}
	owned.Namespace = "apps"
	owned.Name = "shared"
	owned.Spec.Owner = "alice"
	owned.Spec.DefinitionRef = "web"
	owned.Status.Phase = "Ready"

	reader := installedReader(t, projectionClient(t, applicationObject(t, owned)),
		extension.CatalogueEntry{
			ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
			Definition: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:web"},
			},
		})
	page := Page()
	page.Projection12 = true
	for index := range page.Actions {
		if page.Actions[index].ID == RollbackAction {
			page.Actions[index].RequiredRoles = extension.ActionRoles(write.RoleOwner)
		}
	}
	service := pages.New(centeredDeclarations{page: page}, pages.Config{
		Readings: reader,
		Now:      func() time.Time { return time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC) },
	})

	member, failure := service.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember}, PageID)
	if failure != nil {
		t.Fatalf("member read: %v", failure)
	}
	memberRow := itemNamed(t, member, InstalledItem).Rows[0]
	if !memberRow.Writable || memberRow.Entry == nil {
		t.Fatalf("member row = %+v, want the upgrade entry", memberRow)
	}
	if value, ok := memberRow.Value.(installedApplication); !ok || value.Links != nil {
		t.Fatalf("member row value = %+v, want no link group without rollback admission", memberRow.Value)
	}

	owner, failure := service.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner}, PageID)
	if failure != nil {
		t.Fatalf("owner read: %v", failure)
	}
	ownerValue, ok := itemNamed(t, owner, InstalledItem).Rows[0].Value.(installedApplication)
	if !ok || ownerValue.Links == nil {
		t.Fatalf("owner row value = %+v, want the whole link group",
			itemNamed(t, owner, InstalledItem).Rows[0].Value)
	}
}
