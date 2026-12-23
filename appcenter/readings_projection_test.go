package appcenter

// Unit coverage for the page projections APPSTORE-C-78, APPSTORE-C-79 and
// APPSTORE-C-24 define: the installed list and the upgrade entry are built from
// the applications the reading session may see, and every field they render is
// the one the application object, the catalogue entry or the framework's
// preflight report carries. These cases read the product reader directly; the
// control plane and the page shell are not involved, so the judgement under
// test is the product's own.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/catalogue"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/write"
)

// The served resources the readings list.
var (
	applicationsResource = schema.GroupVersionResource{
		Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: "applications",
	}
	definitionsResource = schema.GroupVersionResource{
		Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: "applicationdefinitions",
	}
)

// applicationObject renders one typed application as the stored object the
// reader decodes.
func applicationObject(t *testing.T, application v1beta1.Application) *v1beta1.Application {
	t.Helper()
	application.APIVersion = v1beta1.GroupVersion.String()
	application.Kind = "Application"
	return &application
}

// definitionObject renders one definition carrying the catalogue source label
// the upgrade path reads.
func definitionObject(t *testing.T, name, source string) *v1beta1.ApplicationDefinition {
	t.Helper()
	definition := &v1beta1.ApplicationDefinition{}
	definition.Name = name
	definition.APIVersion = v1beta1.GroupVersion.String()
	definition.Kind = "ApplicationDefinition"
	if source != "" {
		definition.Labels = map[string]string{catalogue.SourceLabel: source}
	}
	return definition
}

// projectionClient builds the cluster seam the readings list through. The list
// kinds are named so the fake client answers a CRD list the way the API server
// does.
func projectionClient(t *testing.T, objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatalf("register the kernel scheme: %v", err)
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			applicationsResource: "ApplicationList",
			definitionsResource:  "ApplicationDefinitionList",
		},
		objects...,
	)
}

// installedReader builds a reader over one catalogue offering and one cluster.
func installedReader(t *testing.T, client *dynamicfake.FakeDynamicClient, offerings ...extension.CatalogueEntry) Readings {
	t.Helper()
	return NewReadings(catalogue.New(declarations{sources: []extension.CatalogueSource{{
		ID: "kos-appstore", Sync: "pull", Entries: offerings,
	}}}, client), client, nil, nil)
}

// installedOf reads the installed item for one session.
func installedOf(t *testing.T, reader Readings, session identity.Session) []installedApplication {
	t.Helper()
	reading, failure := reader.Read(context.Background(), session,
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure != nil {
		t.Fatalf("read the installed item: %v", failure)
	}
	installed, ok := reading.Value.([]installedApplication)
	if !ok {
		t.Fatalf("installed value = %T, want the rendered application list", reading.Value)
	}
	return installed
}

// applicationNamed returns one rendered application by name.
func applicationNamed(t *testing.T, installed []installedApplication, name string) installedApplication {
	t.Helper()
	for _, application := range installed {
		if application.Name == name {
			return application
		}
	}
	t.Fatalf("the installed list carries no application %q: %+v", name, installed)
	return installedApplication{}
}

// TestInstalledList__rendersTheApplicationsTheSessionMaySeeWithTheUpdateTheEntryOffers
// checks the served installed list: visibility is the policy's (KOSD-C-59), the
// phase, health and conditions are the application's (KOSD-C-33), and the
// update is the catalogue entry's target when it differs from the applied
// baseline (APPSTORE-C-79, APPSTORE-C-80).
func TestInstalledList__rendersTheApplicationsTheSessionMaySeeWithTheUpdateTheEntryOffers(t *testing.T) {
	alice := v1beta1.Application{}
	alice.Namespace = "apps"
	alice.Name = "notes"
	alice.Spec.Owner = "alice"
	alice.Spec.DefinitionRef = "web"
	alice.Status.Phase = "Ready"
	alice.Status.Health.State = "Healthy"
	alice.Status.Conditions = []metav1.Condition{{
		Type: "Reconciled", Status: metav1.ConditionTrue, Reason: "Applied",
	}}
	alice.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:old"}

	bob := v1beta1.Application{}
	bob.Namespace = "apps"
	bob.Name = "bobs"
	bob.Spec.Owner = "bob"
	bob.Spec.DefinitionRef = "web"

	guest := v1beta1.Application{}
	guest.Namespace = "apps"
	guest.Name = "shared"
	guest.Spec.DefinitionRef = "web"
	guest.Spec.Visibility.AllowGuests = true

	reader := installedReader(t, projectionClient(t,
		applicationObject(t, alice), applicationObject(t, bob), applicationObject(t, guest),
	), extension.CatalogueEntry{
		ID:      "web",
		Display: extension.CatalogueDisplay{Name: "Web"},
		Definition: v1beta1.ApplicationDefinitionSpec{
			Package: v1beta1.PackageIdentity{Version: "1.1.0", Digest: "sha256:new"},
		},
	})

	owner := installedOf(t, reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if len(owner) != 3 {
		t.Fatalf("owner installed list = %+v, want every application", owner)
	}

	aliceList := installedOf(t, reader, identity.Session{Username: "alice", Role: write.RoleMember})
	if len(aliceList) != 1 {
		t.Fatalf("member installed list = %+v, want only the application she owns", aliceList)
	}
	rendered := applicationNamed(t, aliceList, "notes")
	if rendered.Namespace != "apps" || rendered.Definition != "web" {
		t.Fatalf("application = %+v, want the object's namespace and definition", rendered)
	}
	if rendered.Phase != "Ready" || rendered.Health != "Healthy" {
		t.Fatalf("application = %+v, want the phase and health the object carries", rendered)
	}
	if len(rendered.Conditions) != 1 || rendered.Conditions[0].Type != "Reconciled" ||
		rendered.Conditions[0].Status != "True" || rendered.Conditions[0].Reason != "Applied" {
		t.Fatalf("conditions = %+v, want the application's own condition", rendered.Conditions)
	}
	if !rendered.Update.Available || rendered.Update.Version != "1.1.0" || rendered.Update.Digest != "sha256:new" {
		t.Fatalf("update = %+v, want the offered target", rendered.Update)
	}
	if rendered.Update.InstalledDigest != "sha256:old" {
		t.Fatalf("installed digest = %q, want the applied baseline", rendered.Update.InstalledDigest)
	}

	guestList := installedOf(t, reader, identity.Session{Username: "visitor", Role: write.RoleGuest})
	if len(guestList) != 1 || guestList[0].Name != "shared" {
		t.Fatalf("guest installed list = %+v, want only the guest-visible application", guestList)
	}

	unlisted := installedOf(t, reader, identity.Session{Username: "carol", Role: write.RoleMember})
	if len(unlisted) != 0 {
		t.Fatalf("unlisted member installed list = %+v, want nothing", unlisted)
	}
}

// TestUpgradeEntry__keepsTheCatalogueStateOfTheApplicationsTheSessionMaySee
// checks the upgrade entry: only visible applications appear (APPSTORE-C-78), a
// definition an active source still offers is Available and one whose source is
// gone is SourceMissing (APPSTORE-C-24), and an application with no catalogue
// definition or no definition reference has no upgrade path.
func TestUpgradeEntry__keepsTheCatalogueStateOfTheApplicationsTheSessionMaySee(t *testing.T) {
	web := v1beta1.Application{}
	web.Namespace = "apps"
	web.Name = "notes"
	web.Spec.Owner = "alice"
	web.Spec.DefinitionRef = "web"
	web.Status.Phase = "Ready"
	web.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:old"}

	legacy := v1beta1.Application{}
	legacy.Namespace = "apps"
	legacy.Name = "old"
	legacy.Spec.Owner = "alice"
	legacy.Spec.DefinitionRef = "legacy"

	detached := v1beta1.Application{}
	detached.Namespace = "apps"
	detached.Name = "direct"
	detached.Spec.Owner = "alice"
	detached.Spec.DefinitionRef = "detached"

	noReference := v1beta1.Application{}
	noReference.Namespace = "apps"
	noReference.Name = "bare"
	noReference.Spec.Owner = "alice"

	// hidden is upgradeable under exactly the same catalogue conditions as
	// notes — the same definition, the same active source, the same applied
	// baseline — and differs only in who may see it. Without it, a projection
	// that returned every catalogue path would still satisfy the two assertions
	// above.
	hidden := v1beta1.Application{}
	hidden.Namespace = "apps"
	hidden.Name = "hidden"
	hidden.Spec.Owner = "bob"
	hidden.Spec.DefinitionRef = "web"
	hidden.Status.Phase = "Ready"
	hidden.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:old"}

	client := projectionClient(t,
		definitionObject(t, "web", "kos-appstore"),
		definitionObject(t, "legacy", "retired-source"),
		definitionObject(t, "detached", ""),
		applicationObject(t, web), applicationObject(t, legacy),
		applicationObject(t, detached), applicationObject(t, noReference),
		applicationObject(t, hidden),
	)
	reader := NewReadings(catalogue.New(declarations{sources: []extension.CatalogueSource{{
		ID: "kos-appstore", Sync: "pull",
		Entries: []extension.CatalogueEntry{{
			ID:      "web",
			Display: extension.CatalogueDisplay{Name: "Web"},
			Definition: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Version: "1.1.0", Digest: "sha256:new"},
			},
		}},
	}}}, client), client, nil, nil)

	reading, failure := reader.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember},
		extension.PageItem{ID: UpgradesItem, Reference: UpgradesRef})
	if failure != nil {
		t.Fatalf("read the upgrades item: %v", failure)
	}
	upgrades, ok := reading.Value.([]upgradePath)
	if !ok {
		t.Fatalf("upgrades value = %T, want the rendered upgrade paths", reading.Value)
	}
	if len(upgrades) != 2 {
		t.Fatalf("upgrade paths = %+v, want the two catalogue-backed applications", upgrades)
	}
	if upgrades[0].Name != "notes" || upgrades[0].State != catalogue.UpgradeAvailable {
		t.Errorf("first path = %+v, want the active source reported as available", upgrades[0])
	}
	if upgrades[1].Name != "old" || upgrades[1].State != catalogue.UpgradeSourceMissing {
		t.Errorf("second path = %+v, want the retired source reported as missing", upgrades[1])
	}
	if upgrades[0].Phase != "Ready" || !upgrades[0].Update.Available || upgrades[0].Update.Version != "1.1.0" {
		t.Errorf("path = %+v, want the application phase and the offered target", upgrades[0])
	}
	if len(reading.Rows) != len(upgrades) {
		t.Fatalf("rows = %d, want one per upgrade path (%d)", len(reading.Rows), len(upgrades))
	}
	for _, row := range reading.Rows {
		if !row.Writable || row.Reason != "" {
			t.Fatalf("row = %+v, want a writable upgrade row", row)
		}
		if _, ok := row.Value.(upgradePath); !ok {
			t.Fatalf("row value = %T, want the rendered upgrade path", row.Value)
		}
	}

	// The control for the filter: a session that may see every application gets
	// the invisible one too, from the same catalogue state and with the same
	// target, so the absence above is visibility and not the catalogue's
	// judgement (APPSTORE-C-78).
	ownerReading, failure := reader.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner},
		extension.PageItem{ID: UpgradesItem, Reference: UpgradesRef})
	if failure != nil {
		t.Fatalf("read the upgrades item as the owner: %v", failure)
	}
	ownerUpgrades, ok := ownerReading.Value.([]upgradePath)
	if !ok {
		t.Fatalf("owner upgrades value = %T, want the rendered upgrade paths", ownerReading.Value)
	}
	if len(ownerUpgrades) != 3 {
		t.Fatalf("owner upgrade paths = %+v, want every application the catalogue backs", ownerUpgrades)
	}
	if len(ownerReading.Rows) != len(ownerUpgrades) {
		t.Fatalf("owner rows = %d, want one per upgrade path (%d)", len(ownerReading.Rows), len(ownerUpgrades))
	}
	for _, row := range ownerReading.Rows {
		if !row.Writable || row.Reason != "" {
			t.Fatalf("owner row = %+v, want a writable upgrade row", row)
		}
	}
	for _, path := range ownerUpgrades {
		if path.Name != "hidden" {
			continue
		}
		if path.State != catalogue.UpgradeAvailable || !path.Update.Available || path.Update.Version != "1.1.0" {
			t.Fatalf("hidden path = %+v, want the same available target the visible application carries", path)
		}
		if path.Phase != "Ready" || path.Definition != "web" {
			t.Fatalf("hidden path = %+v, want the application's own phase and definition", path)
		}
		return
	}
	t.Fatal("the owner upgrade paths carry no entry for the application only another member may see")
}

// TestRead__reportsAClusterFailureInsteadOfAPartialList checks the failure
// channel: a read that cannot list the applications fails the item, so the page
// shows an error instead of an empty list that looks like "no application"
// (KOSD-C-64).
func TestRead__reportsAClusterFailureInsteadOfAPartialList(t *testing.T) {
	client := projectionClient(t)
	client.PrependReactor("list", "applications", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the cluster is unreachable")
	})
	reader := installedReader(t, client)

	_, failure := reader.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure == nil {
		t.Fatal("read the installed item against an unreachable cluster: want a failure")
	}
}

// TestRead__failsAnApplicationItCannotDecode checks that a stored object the
// reader cannot decode fails the read rather than being silently dropped from a
// list the operator would read as complete.
func TestRead__failsAnApplicationItCannotDecode(t *testing.T) {
	broken := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": v1beta1.GroupVersion.String(),
		"kind":       "Application",
		"metadata":   map[string]any{"name": "broken", "namespace": "apps"},
		"status":     "not an object",
	}}
	reader := installedReader(t, projectionClient(t, broken))

	_, failure := reader.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure == nil {
		t.Fatal("read an application the reader cannot decode: want a failure")
	}
}

// TestRead__servesEmptyListsWithoutAClientOrApplications checks the empty
// states: a reader without a cluster client answers empty lists rather than
// failing, and an upgrade read with no catalogue answers nothing.
func TestRead__servesEmptyListsWithoutAClientOrApplications(t *testing.T) {
	reader := NewReadings(catalogue.New(declarations{}, nil), nil, nil, nil)
	session := identity.Session{Username: "alice", Role: write.RoleMember}

	installed := installedOf(t, reader, session)
	if installed == nil || len(installed) != 0 {
		t.Fatalf("installed = %v, want an empty list", installed)
	}

	reading, failure := reader.Read(context.Background(), session,
		extension.PageItem{ID: UpgradesItem, Reference: UpgradesRef})
	if failure != nil {
		t.Fatalf("read the upgrades item: %v", failure)
	}
	upgrades, ok := reading.Value.([]upgradePath)
	if !ok || upgrades == nil || len(upgrades) != 0 {
		t.Fatalf("upgrades = %#v, want an empty list", reading.Value)
	}

	client := projectionClient(t)
	withoutCatalogue := NewReadings(nil, client, nil, nil)
	barereading, failure := withoutCatalogue.Read(context.Background(), session,
		extension.PageItem{ID: UpgradesItem, Reference: UpgradesRef})
	if failure != nil {
		t.Fatalf("read the upgrades item without a catalogue: %v", failure)
	}
	if paths, ok := barereading.Value.([]upgradePath); !ok || len(paths) != 0 {
		t.Fatalf("upgrades without a catalogue = %#v, want an empty list", barereading.Value)
	}
}

// TestRead__stampsTheInjectedObservationTime checks that the value carries the
// reader's clock as the observation time (KOSD-C-13): the shell's stale marker
// compares against that moment, not against the wall clock of the renderer.
func TestRead__stampsTheInjectedObservationTime(t *testing.T) {
	observed := time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC)
	reader := NewReadings(catalogue.New(declarations{}, nil), nil, nil, func() time.Time { return observed })

	reading, failure := reader.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember},
		extension.PageItem{ID: EntriesItem, Reference: EntriesRef})
	if failure != nil {
		t.Fatalf("read the entries item: %v", failure)
	}
	if !reading.ObservedAt.Equal(observed) {
		t.Fatalf("observed at = %s, want the injected %s", reading.ObservedAt, observed)
	}
}

// TestInstalledList__carriesTheCurrentAndPreviousBaselines covers APPSTORE-C-84:
// a program-management row shows the current and previous successful baselines
// the control plane stores, and carries no per-instance links of its own: the
// shell binds those under the negotiated protocol (APPSTORE-C-87).
func TestInstalledList__carriesTheCurrentAndPreviousBaselines(t *testing.T) {
	notes := v1beta1.Application{}
	notes.Namespace = "apps"
	notes.Name = "notes"
	notes.UID = "uid-notes"
	notes.Spec.Owner = "alice"
	notes.Spec.DefinitionRef = "web"
	notes.Status.Phase = "Ready"
	notes.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:current"}
	notes.Status.PreviousApplied = &v1beta1.AppliedState{DefinitionDigest: "sha256:previous"}

	legacy := v1beta1.Application{}
	legacy.Namespace = "apps"
	legacy.Name = "legacy"
	legacy.Spec.Owner = "alice"
	legacy.Spec.DefinitionRef = "legacy"
	legacy.Status.Phase = "Ready"
	legacy.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:legacy-current"}
	legacy.Status.PreviousApplied = &v1beta1.AppliedState{DefinitionDigest: "sha256:legacy-previous"}

	reader := installedReader(t, projectionClient(t,
		applicationObject(t, notes), applicationObject(t, legacy),
	), extension.CatalogueEntry{
		ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
		Definition: v1beta1.ApplicationDefinitionSpec{
			Package: v1beta1.PackageIdentity{Version: "2.0.0", Digest: "sha256:current"},
		},
	}, extension.CatalogueEntry{
		ID: "legacy", Display: extension.CatalogueDisplay{Name: "Legacy"},
		Definition: v1beta1.ApplicationDefinitionSpec{
			Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:legacy-previous"},
		},
	})

	reading, failure := reader.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure != nil {
		t.Fatalf("read the installed item: %v", failure)
	}
	installed, ok := reading.Value.([]installedApplication)
	if !ok {
		t.Fatalf("installed value = %T, want the rendered application list", reading.Value)
	}
	if len(reading.Rows) != len(installed) {
		t.Fatalf("rows = %d, want one per installed application (%d)", len(reading.Rows), len(installed))
	}
	for _, row := range reading.Rows {
		if !row.Writable || row.Reason != "" {
			t.Fatalf("row = %+v, want a writable owner row", row)
		}
		if _, ok := row.Value.(installedApplication); !ok {
			t.Fatalf("row value = %T, want the rendered application", row.Value)
		}
	}

	rendered := applicationNamed(t, installed, "notes")
	if rendered.UID != "uid-notes" {
		t.Fatalf("row uid = %q, want the authoritative application uid", rendered.UID)
	}
	if rendered.CurrentDigest != "sha256:current" || rendered.CurrentVersion != "2.0.0" {
		t.Fatalf("current baseline = %q/%q, want the applied digest and its catalogue version",
			rendered.CurrentDigest, rendered.CurrentVersion)
	}
	if rendered.PreviousDigest != "sha256:previous" || rendered.PreviousVersion != "" {
		t.Fatalf("previous baseline = %q/%q, want the stored digest without an offered version",
			rendered.PreviousDigest, rendered.PreviousVersion)
	}
	encoded, err := json.Marshal(rendered)
	if err != nil {
		t.Fatalf("marshal the row: %v", err)
	}
	if strings.Contains(string(encoded), `"links"`) {
		t.Fatalf("the domain reading carries links: %s", encoded)
	}

	legacyRendered := applicationNamed(t, installed, "legacy")
	if legacyRendered.CurrentVersion != "" || legacyRendered.PreviousVersion != "1.0.0" {
		t.Fatalf("legacy versions = %q/%q, want the previous digest's catalogue version",
			legacyRendered.CurrentVersion, legacyRendered.PreviousVersion)
	}
}

// TestInstalledRows__keepAReadOnlySessionWithoutAModificationEntry covers
// APPSTORE-C-84's read-only rule: a Guest sees a guest-visible instance but the
// row carries no modification entry, while the Owner's row stays writable
// (KOSD-C-53).
func TestInstalledRows__keepAReadOnlySessionWithoutAModificationEntry(t *testing.T) {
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

	guestReading, failure := reader.Read(context.Background(), identity.Session{Username: "visitor", Role: write.RoleGuest},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure != nil {
		t.Fatalf("read the installed item as a guest: %v", failure)
	}
	if len(guestReading.Rows) != 1 {
		t.Fatalf("guest rows = %+v, want the one visible instance", guestReading.Rows)
	}
	if guestReading.Rows[0].Writable || guestReading.Rows[0].Reason == "" {
		t.Fatalf("guest row = %+v, want a read-only row with a reason", guestReading.Rows[0])
	}

	ownerReading, failure := reader.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure != nil {
		t.Fatalf("read the installed item as the owner: %v", failure)
	}
	if len(ownerReading.Rows) != 1 || !ownerReading.Rows[0].Writable || ownerReading.Rows[0].Reason != "" {
		t.Fatalf("owner rows = %+v, want a writable row", ownerReading.Rows)
	}
}

// TestInstalledRows__followTheInstanceWriteJudgement covers KOSD-C-53's
// row-wise write judgement: a listed Member and a Guest keep their readable
// fields, writable false and the reason, while the Owner and the owning Member
// keep a writable row. The domain reading carries no links for any of them.
func TestInstalledRows__followTheInstanceWriteJudgement(t *testing.T) {
	notes := v1beta1.Application{}
	notes.Namespace = "apps"
	notes.Name = "notes"
	notes.Spec.Owner = "alice"
	notes.Spec.DefinitionRef = "web"
	notes.Spec.Visibility.Members = []string{"carol"}
	notes.Spec.Visibility.AllowGuests = true
	notes.Status.Phase = "Ready"

	reader := installedReader(t, projectionClient(t, applicationObject(t, notes)),
		extension.CatalogueEntry{
			ID: "web", Display: extension.CatalogueDisplay{Name: "Web"},
			Definition: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Version: "1.0.0", Digest: "sha256:web"},
			},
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
		{"guest", identity.Session{Username: "visitor", Role: write.RoleGuest}, false, "当前会话无权修改该目标"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The reader is called outside a page read here, so no admitted-action
			// set reaches it and the write permission alone decides the group.
			reading, failure := reader.Read(context.Background(), tc.session,
				extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
			if failure != nil {
				t.Fatalf("read the installed item: %v", failure)
			}
			if len(reading.Rows) != 1 {
				t.Fatalf("rows = %+v, want the one visible instance", reading.Rows)
			}
			row := reading.Rows[0]
			if row.Writable != tc.writable {
				t.Fatalf("row writable = %v, want %v", row.Writable, tc.writable)
			}
			if row.Reason != tc.reason {
				t.Fatalf("row reason = %q, want %q", row.Reason, tc.reason)
			}
			installed, ok := reading.Value.([]installedApplication)
			if !ok || len(installed) != 1 {
				t.Fatalf("installed value = %T, want the one rendered application", reading.Value)
			}
			rendered := installed[0]
			rowValue, ok := row.Value.(installedApplication)
			if !ok {
				t.Fatalf("row value = %T, want the rendered application", row.Value)
			}
			encoded, err := json.Marshal(rendered)
			if err != nil {
				t.Fatalf("marshal the row: %v", err)
			}
			if strings.Contains(string(encoded), `"links"`) {
				t.Fatalf("the domain reading carries a links key: %s", encoded)
			}
			if rowValue.Name != rendered.Name || rowValue.Namespace != rendered.Namespace {
				t.Fatalf("row value = %+v, want the same visible instance as %+v", rowValue, rendered)
			}
		})
	}
}

// TestInstalledRows__undecidableWriteRightIsNotAPermissionRefusal covers
// KOSD-C-53's three write states in the domain reading: when the write rule
// cannot read a target's ownership, the row says the right cannot be confirmed
// rather than reporting a permission refusal, while the Owner's row stays
// writable.
func TestInstalledRows__undecidableWriteRightIsNotAPermissionRefusal(t *testing.T) {
	owned := v1beta1.Application{}
	owned.Namespace = "apps"
	owned.Name = "shared"
	owned.UID = "uid-shared"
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

	member, failure := reader.Read(context.Background(), identity.Session{Username: "alice", Role: write.RoleMember},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure != nil {
		t.Fatalf("member read: %v", failure)
	}
	memberRow := member.Rows[0]
	if memberRow.Writable || memberRow.Reason != "暂无法确认目标写权限" {
		t.Fatalf("member row = %+v, want an undecidable write right", memberRow)
	}

	owner, failure := reader.Read(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner},
		extension.PageItem{ID: InstalledItem, Reference: InstalledRef})
	if failure != nil {
		t.Fatalf("owner read: %v", failure)
	}
	if !owner.Rows[0].Writable || owner.Rows[0].Reason != "" {
		t.Fatalf("owner row = %+v, want the Owner's settled write right", owner.Rows[0])
	}
}

// TestInstalledList__rendersTheLastRollbackAndUninstallState covers
// APPSTORE-C-84's progress and blocked facts: the last user rollback and the
// uninstall blocking state travel from the application status unchanged
// (KOSD-C-120, KOSD-C-122).
func TestInstalledList__rendersTheLastRollbackAndUninstallState(t *testing.T) {
	accepted := metav1.NewTime(time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC))
	completed := metav1.NewTime(time.Date(2026, 12, 12, 9, 5, 0, 0, time.UTC))
	blockedSince := metav1.NewTime(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC))

	application := v1beta1.Application{}
	application.Namespace = "apps"
	application.Name = "site"
	application.Spec.Owner = "alice"
	application.Spec.DefinitionRef = "web"
	application.Status.Phase = "Ready"
	application.Status.Rollback = &v1beta1.RollbackStatus{
		Target:       "sha256:previous",
		RenderDigest: "sha256:previous-render",
		Baseline:     "sha256:current-render",
		SpecDigest:   "sha256:spec",
		AcceptedAt:   &accepted,
		CompletedAt:  &completed,
	}
	application.Status.Uninstall = &v1beta1.UninstallStatus{
		Blocked: []v1beta1.ObjectRef{{
			Group: api.Group, Version: v1beta1.GroupVersion.Version,
			Kind: "Endpoint", Namespace: "apps", Name: "site",
		}},
		BlockedSince: &blockedSince,
		Stalled:      true,
	}

	reader := installedReader(t, projectionClient(t, applicationObject(t, application)))
	installed := installedOf(t, reader, identity.Session{Username: "alice", Role: write.RoleMember})
	rendered := applicationNamed(t, installed, "site")

	if rendered.Rollback == nil {
		t.Fatal("rollback state is missing from the row")
	}
	if rendered.Rollback.Target != "sha256:previous" || rendered.Rollback.RenderDigest != "sha256:previous-render" ||
		rendered.Rollback.Baseline != "sha256:current-render" || rendered.Rollback.SpecDigest != "sha256:spec" {
		t.Fatalf("rollback = %+v, want the stored request", rendered.Rollback)
	}
	if rendered.Rollback.AcceptedAt == nil || rendered.Rollback.CompletedAt == nil ||
		!rendered.Rollback.AcceptedAt.Time.Equal(accepted.Time) || !rendered.Rollback.CompletedAt.Time.Equal(completed.Time) {
		t.Fatalf("rollback times = %+v, want the accepted and completed moments", rendered.Rollback)
	}
	if rendered.Uninstall == nil || len(rendered.Uninstall.Blocked) != 1 ||
		rendered.Uninstall.Blocked[0].Kind != "Endpoint" || !rendered.Uninstall.Stalled ||
		rendered.Uninstall.BlockedSince == nil || !rendered.Uninstall.BlockedSince.Time.Equal(blockedSince.Time) {
		t.Fatalf("uninstall = %+v, want the blocked state", rendered.Uninstall)
	}
}
