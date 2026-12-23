package appcenter

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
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

// readyInstanceActions reports the page declaration as ready, the way a process
// that registered the six v1 handlers does (APPSTORE-C-87).
type readyInstanceActions struct{}

// Ready implements pages.InstanceActions.
func (readyInstanceActions) Ready(page extension.Page) bool {
	_, problems := extension.DeclaredInstanceActionProtocol(page)
	return len(problems) == 0
}

// projectorCall is one row the shell handed to the row projector.
type projectorCall struct {
	row           pages.Row
	protocolReady bool
	admitted      []string
}

// recordingProjector is the shell's row-projection seam: it keeps the rows the
// page handed over and returns the domain's write judgement, so a case observes
// the protocol handshake without repeating the shell's projection rules.
type recordingProjector struct {
	calls []projectorCall
}

// ProjectRow implements pages.RowProjector.
func (p *recordingProjector) ProjectRow(_ context.Context, _ identity.Session, _ extension.Page, _ extension.PageItem, row pages.Row, protocolReady bool, admitted []string) pages.RowProjection {
	p.calls = append(p.calls, projectorCall{row: row, protocolReady: protocolReady, admitted: admitted})
	return pages.RowProjection{Value: row.Value, Writable: row.Writable, Reason: row.Reason}
}

// negotiatedContext carries the exact v1 negotiation result the page API reads.
func negotiatedContext() context.Context {
	return pages.WithInstanceActionProtocol(context.Background(), controlplane.InstanceActionProtocol{Present: true, Valid: true})
}

// appCenterFixture builds one guest-visible installed application, the page
// shell over its reader, and the recording row projector.
func appCenterFixture(t *testing.T) (*pages.Service, *recordingProjector) {
	t.Helper()
	shared := v1beta1.Application{}
	shared.Namespace = "apps"
	shared.Name = "shared"
	shared.UID = "uid-shared"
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
	projector := &recordingProjector{}
	page := Page()
	// The loader attributes a declared page to the contribution that declared it
	// (KOSD-C-18); this builds the declaration directly, so it sets the owner.
	page.Contributor = Identifier
	// The loader marks a page carrying requiredRoles as the API 1.2 projection
	// (KOSD-C-18); this builds the declaration directly, so it sets the marker.
	page.Projection12 = true
	service := pages.New(centeredDeclarations{page: page}, pages.Config{
		Readings:        reader,
		Now:             func() time.Time { return time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC) },
		InstanceActions: readyInstanceActions{},
		RowProjector:    projector,
	})
	return service, projector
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

// TestPageRead__closedProtocolHidesInstanceActionsAndKeepsRowsReadable covers
// APPSTORE-C-87 at the page boundary: without the v1 negotiation header the
// shell omits the three instance actions and every instance row stays
// read-only, while the readable fields and an existing read-only reason stay.
func TestPageRead__closedProtocolHidesInstanceActionsAndKeepsRowsReadable(t *testing.T) {
	service, projector := appCenterFixture(t)

	owner, failure := service.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner}, PageID)
	if failure != nil {
		t.Fatalf("read the app-center page as the owner: %v", failure)
	}
	if len(owner.Actions) != 1 || owner.Actions[0].ID != InstallAction {
		t.Fatalf("actions = %+v, want only the install entry", owner.Actions)
	}
	if entry := owner.Actions[0].Entry; entry.Method != http.MethodPost || entry.Path != ApplicationPath {
		t.Fatalf("install entry = %+v, want POST %s", entry, ApplicationPath)
	}
	if owner.InstanceActionProtocol != "" {
		t.Fatalf("protocol = %q, want no negotiated marker", owner.InstanceActionProtocol)
	}
	installed := itemNamed(t, owner, InstalledItem)
	if !installed.RowWise || len(installed.Rows) != 1 {
		t.Fatalf("installed item = %+v, want one row-wise instance row", installed)
	}
	ownerRow := installed.Rows[0]
	if ownerRow.Writable || ownerRow.Entry != nil || ownerRow.Reason != "当前部署不支持实例操作" {
		t.Fatalf("owner row = %+v, want the read-only protocol reason and no entry", ownerRow)
	}
	value, ok := ownerRow.Value.(map[string]any)
	if !ok || value["name"] != "shared" || value["namespace"] != "apps" {
		t.Fatalf("owner row value = %+v, want the readable instance identity", ownerRow.Value)
	}
	if len(projector.calls) != 0 {
		t.Fatalf("projector called without negotiation: %+v", projector.calls)
	}

	guest, failure := service.Read(context.Background(), identity.Session{Username: "visitor", Role: write.RoleGuest}, PageID)
	if failure != nil {
		t.Fatalf("read the app-center page as a guest: %v", failure)
	}
	guestRow := itemNamed(t, guest, InstalledItem).Rows[0]
	if guestRow.Writable || guestRow.Entry != nil || guestRow.Reason != "该动作对当前角色没有修改入口" {
		t.Fatalf("guest row = %+v, want the role reason and no entry", guestRow)
	}
}

// TestPageRead__negotiatedProtocolListsTheDeclaredActionsForWriters covers
// APPSTORE-C-84 and APPSTORE-C-87 through the page shell: with the exact v1
// header and a ready contribution, Owner and Member receive the install entry
// and the three instance admission routes, Guest receives none, and the row
// projector is handed each writable row with the admitted action set.
func TestPageRead__negotiatedProtocolListsTheDeclaredActionsForWriters(t *testing.T) {
	service, projector := appCenterFixture(t)
	ctx := negotiatedContext()
	for name, session := range map[string]identity.Session{
		"owner":         {Username: "root", Role: write.RoleOwner},
		"owning member": {Username: "bob", Role: write.RoleMember},
	} {
		rendered, failure := service.Read(ctx, session, PageID)
		if failure != nil {
			t.Fatalf("%s read: %v", name, failure)
		}
		if rendered.InstanceActionProtocol != extension.InstanceActionProtocolVersion {
			t.Fatalf("%s protocol = %q, want %q", name, rendered.InstanceActionProtocol, extension.InstanceActionProtocolVersion)
		}
		actions := map[string]pages.Action{}
		for _, action := range rendered.Actions {
			actions[action.ID] = action
		}
		for id, want := range map[string]string{
			InstallAction:   ApplicationPath,
			UpgradeAction:   extension.InstanceActionGenericPath,
			RollbackAction:  extension.InstanceActionGenericPath,
			UninstallAction: extension.InstanceActionGenericPath,
		} {
			action, found := actions[id]
			if !found || action.Entry.Method != http.MethodPost || action.Entry.Path != want {
				t.Fatalf("%s action %s = %+v, want POST %s", name, id, action, want)
			}
		}
		installed := itemNamed(t, rendered, InstalledItem)
		if !installed.RowWise || len(installed.Rows) != 1 || !installed.Rows[0].Writable {
			t.Fatalf("%s installed item = %+v, want one writable row", name, installed)
		}
	}
	if len(projector.calls) < 2 {
		t.Fatalf("projector calls = %d, want the writer rows projected", len(projector.calls))
	}
	for _, call := range projector.calls {
		if !call.protocolReady {
			t.Fatalf("projector call = %+v, want protocolReady true", call)
		}
		for _, admitted := range []string{UpgradeAction, RollbackAction, UninstallAction} {
			if !slices.Contains(call.admitted, admitted) {
				t.Fatalf("admitted = %v, want %q admitted to the projector", call.admitted, admitted)
			}
		}
	}

	beforeGuest := len(projector.calls)
	guest, failure := service.Read(ctx, identity.Session{Username: "visitor", Role: write.RoleGuest}, PageID)
	if failure != nil {
		t.Fatalf("guest read: %v", failure)
	}
	if len(guest.Actions) != 0 {
		t.Fatalf("guest actions = %+v, want none", guest.Actions)
	}
	item := itemNamed(t, guest, InstalledItem)
	if len(item.Rows) != 1 {
		t.Fatalf("guest installed item = %+v, want one row-wise instance row", item)
	}
	row := item.Rows[0]
	if row.Writable || row.Entry != nil || row.Reason != "该动作对当前角色没有修改入口" {
		t.Fatalf("guest row = %+v, want no entry and the role reason", row)
	}
	if item.Reason != "该会话没有可写的行" {
		t.Fatalf("guest item reason = %q, want the no-writable-row reason", item.Reason)
	}
	if len(projector.calls) != beforeGuest {
		t.Fatalf("projector called for a role-refused read: %+v", projector.calls[beforeGuest:])
	}
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("marshal the guest item: %v", err)
	}
	if strings.Contains(string(encoded), `"links"`) {
		t.Fatalf("guest item carries a links key: %s", encoded)
	}
}
