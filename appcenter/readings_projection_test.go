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
	"errors"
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
