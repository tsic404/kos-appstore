// Readings resolves the app-center page's items (APPSTORE-C-31): the entries
// item lays the install parameters out as the form fields the config structure
// generates (APPSTORE-C-31), the installed item carries the applications the
// reading session may see with the phase it reads from the object
// (APPSTORE-C-78, APPSTORE-C-79), and the upgrades item carries those
// applications' catalogue upgrade paths (APPSTORE-C-24, APPSTORE-C-79). The
// value is read at request time, so the observation time is the read time and
// the shell's stale marker compares against it (KOSD-C-13).
package appcenter

import (
	"context"
	"net/url"
	"slices"
	"sort"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"

	"github.com/tsic404/kos-sdk/manifest"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/access"
	"github.com/tsic404/kosd/pkg/catalogue"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages"
	"github.com/tsic404/kosd/pkg/pages/cluster"
)

// Readings serves the app-center page over the catalogue domain and the
// application objects it projects.
type Readings struct {
	catalogue *catalogue.Service
	// dynamic reads the applications the page projects; nil serves an empty
	// installed list.
	dynamic dynamic.Interface
	// apps are the window applications the offering package declares (KOSD-C-73).
	// A permission set belongs to a declared application, so an entry with no
	// declaration shows none (APPSTORE-C-77).
	apps []manifest.AppManifest
	now  func() time.Time
}

// NewReadings builds the page reader. client reads the cluster objects the page
// projects; nil serves no application. apps carries the window applications the
// offering package declares; nil declares none. now supplies the observation
// time; nil reads the clock at request time.
func NewReadings(service *catalogue.Service, client dynamic.Interface, apps []manifest.AppManifest, now func() time.Time) Readings {
	if now == nil {
		now = time.Now
	}
	return Readings{catalogue: service, dynamic: client, apps: apps, now: now}
}

// offer is one catalogue entry as the app-center page renders it (APPSTORE-C-24,
// APPSTORE-C-31). The catalogue's judgement travels unchanged, so an entry that
// cannot be installed carries the reason and missing capabilities the write path
// refuses it with; the install parameters are the form fields generated from the
// entry's config structure, which the shell lays out as the submission form
// (KOSD-C-32).
type offer struct {
	catalogue.Entry
	// Config replaces the raw structure the catalogue read model carries with the
	// fields generated from it; the catalogue API still serves that structure.
	// encoding/json prefers this shallower field over the embedded one.
	Config []pages.FormField `json:"config"`
	// Permissions is the capability set the package declares for the window
	// application this entry installs (APPSTORE-C-77, KOSD-C-73). The entry
	// detail and the install confirmation render this one value: a permission the
	// declaration omits never appears, and there is no grant entry to add it.
	// Empty means the entry installs no window application or one that declares
	// no capability.
	Permissions []string `json:"permissions"`
}

// conditionView is one application condition as the page renders it (KOSD-C-07).
// The type, status, reason and message travel unchanged, so the progress and the
// result the page shows are the facts the application object carries.
type conditionView struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// previewView is the upgrade preflight report the framework wrote on the
// application (KOSD-C-34). It carries the config and render changes and the
// items the preflight refuses, so the page presents the framework's judgement
// instead of repeating it.
type previewView struct {
	// Target is the package digest the current spec names.
	Target string `json:"target,omitempty"`
	// SpecDigest is the digest of the spec that requests the target.
	SpecDigest string `json:"specDigest,omitempty"`
	// RenderDigest is the digest of the manifest set the target writes.
	RenderDigest string `json:"renderDigest,omitempty"`
	// ConfigChanges lists the config fields the upgrade rewrites; a changed
	// default appears here as the value the baseline held and the value the
	// upgrade writes.
	ConfigChanges []v1beta1.ConfigChange `json:"configChanges"`
	// RenderChanges lists the manifests the upgrade creates, rewrites or drops.
	RenderChanges []v1beta1.RenderChange `json:"renderChanges"`
	// Irreversible lists the items the preflight refuses (KOSD-C-34).
	Irreversible []v1beta1.IrreversibleItem `json:"irreversible"`
	// Migrations names the migration objects a storage-class change requires.
	Migrations []v1beta1.ObjectRef `json:"migrations"`
	// RolledBack reports that this target was applied and reverted.
	RolledBack bool `json:"rolledBack"`
}

// updateView is the update the catalogue offers one installed application
// (APPSTORE-C-79, APPSTORE-C-80).
type updateView struct {
	// Available reports that the offered package differs from the baseline the
	// application applied, so an update is available.
	Available bool `json:"available"`
	// Version is the target version the catalogue entry declares.
	Version string `json:"version,omitempty"`
	// Digest is the target package digest the catalogue entry declares.
	Digest string `json:"digest,omitempty"`
	// InstalledDigest is the package digest the applied baseline rendered from.
	InstalledDigest string `json:"installedDigest,omitempty"`
	// Preview is the framework's preflight report once the target is requested;
	// a page read never computes a second one (KOSD-C-34).
	Preview *previewView `json:"preview,omitempty"`
}

// rollbackView is the last user rollback request and its outcome as the page
// shows it (KOSD-C-120). The target and baseline are the digests the rollback
// was judged against; a completed rollback is never the automatic rollback
// marker of the upgrade report (C-34).
type rollbackView struct {
	// Target is the package digest of the previous successful baseline.
	Target string `json:"target,omitempty"`
	// RenderDigest is the render digest of that baseline.
	RenderDigest string `json:"renderDigest,omitempty"`
	// Baseline is the render digest of the effective version when the request
	// was accepted.
	Baseline string `json:"baseline,omitempty"`
	// SpecDigest is the digest of the spec stored when the rollback was accepted.
	SpecDigest string `json:"specDigest,omitempty"`
	// AcceptedAt is when the request was accepted.
	AcceptedAt *metav1.Time `json:"acceptedAt,omitempty"`
	// CompletedAt is when the rolled-back baseline became effective.
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`
	// Failed explains a rollback that could not complete.
	Failed string `json:"failed,omitempty"`
}

// uninstallView is the uninstall blocking state the page shows while the
// instance is still visible (KOSD-C-33, KOSD-C-122).
type uninstallView struct {
	// Blocked lists the objects that have not gone away yet.
	Blocked []v1beta1.ObjectRef `json:"blocked"`
	// BlockedSince is when the first blocking object was observed.
	BlockedSince *metav1.Time `json:"blockedSince,omitempty"`
	// Stalled reports a block that has outlasted the stall window.
	Stalled bool `json:"stalled"`
}

// instanceLinks are the per-instance reads the console session page uses for
// the rollback preview, the uninstall preview and the change history
// (KOSD-C-120, KOSD-C-122, KOSD-C-123). The paths are the control plane's; the
// page owns no second copy of their semantics. Only a writable row carries
// them (APPSTORE-C-84).
type instanceLinks struct {
	RollbackPreflight  string `json:"rollbackPreflight"`
	UninstallPreflight string `json:"uninstallPreflight"`
	Changes            string `json:"changes"`
}

// installedApplication is one application the reading session may see as the
// program-management row renders it (APPSTORE-C-84, APPSTORE-C-78). Current and
// previous digests are the application's own baselines (KOSD-C-34, KOSD-C-120);
// the versions are the catalogue's labels for those digests when it still offers
// them. Links is present only on a row the session may write, so a read-only
// row omits the key entirely.
type installedApplication struct {
	Namespace       string          `json:"namespace"`
	Name            string          `json:"name"`
	Definition      string          `json:"definition,omitempty"`
	Phase           string          `json:"phase,omitempty"`
	Health          string          `json:"health,omitempty"`
	Conditions      []conditionView `json:"conditions"`
	CurrentDigest   string          `json:"currentDigest,omitempty"`
	CurrentVersion  string          `json:"currentVersion,omitempty"`
	PreviousDigest  string          `json:"previousDigest,omitempty"`
	PreviousVersion string          `json:"previousVersion,omitempty"`
	Rollback        *rollbackView   `json:"rollback,omitempty"`
	Uninstall       *uninstallView  `json:"uninstall,omitempty"`
	Links           *instanceLinks  `json:"links,omitempty"`
	Update          updateView      `json:"update"`
}

// upgradePath is one installed application's catalogue upgrade path with the
// update the offered entry carries (APPSTORE-C-24, APPSTORE-C-79). The state is
// the catalogue's judgement: Available while an active source offers the
// definition, SourceMissing once its source is gone.
type upgradePath struct {
	Namespace  string     `json:"namespace"`
	Name       string     `json:"name"`
	Definition string     `json:"definition"`
	State      string     `json:"state"`
	Phase      string     `json:"phase,omitempty"`
	Update     updateView `json:"update"`
}

// Read resolves one declared item of the app-center page for the reading
// session. The entry list is not an application list, so visibility does not
// filter it (APPSTORE-C-78); the installed list and the upgrade entry carry only
// the applications the session may see (KOSD-C-59).
func (r Readings) Read(ctx context.Context, session identity.Session, item extension.PageItem) (pages.Reading, *controlplane.Error) {
	observedAt := r.now()
	switch item.Reference {
	case EntriesRef:
		return pages.Reading{Value: r.offers(), ObservedAt: observedAt}, nil
	case InstalledRef:
		installed, rows, failure := r.installed(ctx, session)
		if failure != nil {
			return pages.Reading{}, failure
		}
		return pages.Reading{Value: installed, ObservedAt: observedAt, Rows: rows}, nil
	case UpgradesRef:
		upgrades, rows, failure := r.upgrades(ctx, session)
		if failure != nil {
			return pages.Reading{}, failure
		}
		return pages.Reading{Value: upgrades, ObservedAt: observedAt, Rows: rows}, nil
	default:
		return pages.Reading{}, unresolved(item.Reference)
	}
}

// offers renders every catalogue entry with the install form its config
// structure generates and the permission set its declared application carries.
// An entry nothing offers stays out, and an empty catalogue renders an empty
// list rather than a missing value.
func (r Readings) offers() []offer {
	entries := r.catalogue.Entries()
	offers := make([]offer, 0, len(entries))
	for _, entry := range entries {
		offers = append(offers, offer{
			Entry:       entry,
			Config:      pages.FormOf(entry.Config),
			Permissions: declaredPermissions(r.apps, entry.ID),
		})
	}
	return offers
}

// installed lists the applications the session may see as the
// program-management rows render them: the phase, health and conditions the
// application object carries (KOSD-C-33), the current and previous successful
// baselines (KOSD-C-34, KOSD-C-120), the last rollback and uninstall state, and
// the update the catalogue offers (APPSTORE-C-79, APPSTORE-C-80). Each row is
// judged for the session's write permission: only a writable row carries the
// per-instance links, and a read-only account receives no modification entry
// and no link (KOSD-C-53, APPSTORE-C-84).
func (r Readings) installed(ctx context.Context, session identity.Session) ([]installedApplication, []pages.Row, *controlplane.Error) {
	applications, failure := r.applications(ctx, session)
	if failure != nil {
		return nil, nil, failure
	}
	offered := r.offered()
	installed := make([]installedApplication, 0, len(applications))
	rows := make([]pages.Row, 0, len(applications))
	for _, visible := range applications {
		application := visible.application
		entry, isOffered := offered[application.Spec.DefinitionRef]
		view := installedApplication{
			Namespace:  application.Namespace,
			Name:       application.Name,
			Definition: application.Spec.DefinitionRef,
			Phase:      application.Status.Phase,
			Health:     string(application.Status.Health.State),
			Conditions: conditionsOf(application.Status.Conditions),
			Rollback:   rollbackOf(application.Status.Rollback),
			Uninstall:  uninstallOf(application.Status.Uninstall),
			Update:     updateOf(application, entry, isOffered),
		}
		if applied := application.Status.Applied; applied != nil {
			view.CurrentDigest = applied.DefinitionDigest
			view.CurrentVersion = versionOfDigest(entry, isOffered, applied.DefinitionDigest)
		}
		if previous := application.Status.PreviousApplied; previous != nil {
			view.PreviousDigest = previous.DefinitionDigest
			view.PreviousVersion = versionOfDigest(entry, isOffered, previous.DefinitionDigest)
		}
		writable, reason := r.writable(ctx, session, visible.object)
		if writable {
			view.Links = linksFor(ctx, application.Namespace, application.Name)
		}
		installed = append(installed, view)
		rows = append(rows, pages.Row{Value: view, Writable: writable, Reason: reason})
	}
	return installed, rows, nil
}

// upgrades lists the catalogue upgrade paths of the applications the session may
// see. The path and its state stay the catalogue's judgement (APPSTORE-C-24);
// the page drops the applications the session may not see (APPSTORE-C-78) and
// adds the update the offered entry carries (APPSTORE-C-79). Each path is
// judged for the session's write permission, so a read-only account receives no
// upgrade entry (KOSD-C-53).
func (r Readings) upgrades(ctx context.Context, session identity.Session) ([]upgradePath, []pages.Row, *controlplane.Error) {
	applications, failure := r.applications(ctx, session)
	if failure != nil {
		return nil, nil, failure
	}
	if r.catalogue == nil {
		return []upgradePath{}, []pages.Row{}, nil
	}
	paths, failure := r.catalogue.Upgrades(ctx)
	if failure != nil {
		return nil, nil, failure
	}
	visible := make(map[string]visibleApplication, len(applications))
	for _, application := range applications {
		visible[application.application.Namespace+"/"+application.application.Name] = application
	}
	offered := r.offered()
	upgrades := make([]upgradePath, 0, len(paths))
	rows := make([]pages.Row, 0, len(paths))
	for _, path := range paths {
		application, maySee := visible[path.Namespace+"/"+path.Name]
		if !maySee {
			continue
		}
		entry, isOffered := offered[path.Definition]
		view := upgradePath{
			Namespace:  path.Namespace,
			Name:       path.Name,
			Definition: path.Definition,
			State:      path.State,
			Phase:      application.application.Status.Phase,
			Update:     updateOf(application.application, entry, isOffered),
		}
		writable, reason := r.writable(ctx, session, application.object)
		upgrades = append(upgrades, view)
		rows = append(rows, pages.Row{Value: view, Writable: writable, Reason: reason})
	}
	return upgrades, rows, nil
}

// visibleApplication is one application the session may see together with the
// stored object the write judgement reads (KOSD-C-59).
type visibleApplication struct {
	object      map[string]any
	application v1beta1.Application
}

// applications reads the applications the session may see (KOSD-C-59). The
// visibility rule is the framework's: the cluster reader applies the same
// policy the resource read applies, so the page and a direct read never
// disagree.
func (r Readings) applications(ctx context.Context, session identity.Session) ([]visibleApplication, *controlplane.Error) {
	if r.dynamic == nil {
		return []visibleApplication{}, nil
	}
	reader := r.reader()
	objects, failure := reader.List(ctx, "Application", "")
	if failure != nil {
		return nil, failure
	}
	applications := make([]visibleApplication, 0, len(objects))
	for _, object := range objects {
		visible, failure := reader.Visible(ctx, session, "Application", object)
		if failure != nil {
			return nil, failure
		}
		if !visible {
			continue
		}
		var application v1beta1.Application
		if failure := cluster.Decode(object, &application); failure != nil {
			return nil, failure
		}
		applications = append(applications, visibleApplication{object: object, application: application})
	}
	sort.Slice(applications, func(left, right int) bool {
		if applications[left].application.Namespace != applications[right].application.Namespace {
			return applications[left].application.Namespace < applications[right].application.Namespace
		}
		return applications[left].application.Name < applications[right].application.Name
	})
	return applications, nil
}

// writable judges one instance row for the session's write permission (C-59,
// C-53). The judgement is the control plane's write rule for the stored object.
// A refusal is the rule's settled answer; a read the rule could not settle (the
// cluster could not answer an ownership lookup) is C-53's third state, so an
// unreachable source never reads as a permission decision.
func (r Readings) writable(ctx context.Context, session identity.Session, object map[string]any) (bool, string) {
	source := &judgementSource{ObjectSource: controlplane.NewClusterSource(r.dynamic)}
	policy := &access.Policy{Objects: source}
	_, err := policy.Decide(ctx, access.Session{Username: session.Username, Role: session.Role}, controlplane.Request{
		Verb:    controlplane.VerbUpdate,
		Ref:     cluster.RefOf("Application", object),
		Object:  object,
		Current: object,
	})
	switch {
	case err == nil:
		return true, ""
	case source.failed:
		return false, "暂无法确认目标写权限"
	default:
		return false, "当前会话无权修改该目标"
	}
}

// judgementSource notes whether the write rule asked the cluster and the
// cluster could not answer: a missing object is still a settled answer, while
// any other read error leaves the target's write state undecidable (KOSD-C-53).
type judgementSource struct {
	controlplane.ObjectSource
	failed bool
}

// Get implements controlplane.ObjectSource.
func (s *judgementSource) Get(ctx context.Context, object controlplane.ObjectType, namespace, name string) (controlplane.ObservedObject, error) {
	observed, err := s.ObjectSource.Get(ctx, object, namespace, name)
	if err != nil && !apierrors.IsNotFound(err) {
		s.failed = true
	}
	return observed, err
}

// versionOfDigest names the catalogue version of one applied digest. A digest
// the catalogue no longer offers has no version; the row keeps the digest, which
// is the baseline the control plane stored (KOSD-C-34, KOSD-C-120).
func versionOfDigest(entry catalogue.Entry, offered bool, digest string) string {
	if !offered || digest == "" || entry.Digest != digest {
		return ""
	}
	return entry.Version
}

// rollbackOf renders the last user rollback, or nil when the instance has none
// (KOSD-C-120).
func rollbackOf(status *v1beta1.RollbackStatus) *rollbackView {
	if status == nil {
		return nil
	}
	return &rollbackView{
		Target:       status.Target,
		RenderDigest: status.RenderDigest,
		Baseline:     status.Baseline,
		SpecDigest:   status.SpecDigest,
		AcceptedAt:   status.AcceptedAt,
		CompletedAt:  status.CompletedAt,
		Failed:       status.Failed,
	}
}

// uninstallOf renders the uninstall blocking state, or nil when the instance
// carries none (KOSD-C-33).
func uninstallOf(status *v1beta1.UninstallStatus) *uninstallView {
	if status == nil {
		return nil
	}
	return &uninstallView{
		Blocked:      nonNil(status.Blocked),
		BlockedSince: status.BlockedSince,
		Stalled:      status.Stalled,
	}
}

// linksFor builds the per-instance reads a writable row offers the console
// session page (KOSD-C-120, KOSD-C-122, KOSD-C-123). C-84 defines the group for
// a writable instance row, so it is delivered whole: a read carrying no admitted
// action set is outside a page read and keeps the write permission's judgement,
// while a page read that does not admit both group actions omits the key instead
// of a partial group (KOSD-C-53).
func linksFor(ctx context.Context, namespace, name string) *instanceLinks {
	if admitted, inRead := pages.AdmittedActions(ctx); inRead &&
		(!slices.Contains(admitted, RollbackAction) || !slices.Contains(admitted, UninstallAction)) {
		return nil
	}
	base := "/api/v1/instances/" + url.PathEscape(namespace) + "/" + url.PathEscape(name)
	return &instanceLinks{
		RollbackPreflight:  base + "/rollback-preflight",
		UninstallPreflight: base + "/uninstall-preflight",
		Changes:            base + "/changes",
	}
}

// reader is the cluster read seam for this call.
func (r Readings) reader() *cluster.Reader {
	return &cluster.Reader{Dynamic: r.dynamic, Now: r.now}
}

// offered indexes the catalogue entries by the definition they install.
func (r Readings) offered() map[string]catalogue.Entry {
	entries := map[string]catalogue.Entry{}
	if r.catalogue == nil {
		return entries
	}
	for _, entry := range r.catalogue.Entries() {
		entries[entry.Definition] = entry
	}
	return entries
}

// updateOf projects the update the catalogue offers one application: the entry
// declares a package digest other than the baseline the application applied
// (KOSD-C-32, KOSD-C-34). The version and digest are the entry's, and the
// preview is the preflight report the framework wrote on the application,
// presented unchanged (KOSD-C-34). An application with no baseline offers no
// update.
func updateOf(application v1beta1.Application, entry catalogue.Entry, offered bool) updateView {
	update := updateView{Preview: previewOf(application)}
	applied := application.Status.Applied
	if applied == nil {
		return update
	}
	update.InstalledDigest = applied.DefinitionDigest
	if !offered || applied.DefinitionDigest == "" || entry.Digest == "" {
		return update
	}
	if entry.Digest == applied.DefinitionDigest {
		return update
	}
	update.Available = true
	update.Version = entry.Version
	update.Digest = entry.Digest
	return update
}

// previewOf renders the preflight report the framework wrote, or nil when the
// application carries none (KOSD-C-34).
func previewOf(application v1beta1.Application) *previewView {
	report := application.Status.Upgrade
	if report == nil {
		return nil
	}
	return &previewView{
		Target:        report.Target,
		SpecDigest:    report.SpecDigest,
		RenderDigest:  report.RenderDigest,
		ConfigChanges: nonNil(report.ConfigChanges),
		RenderChanges: nonNil(report.RenderChanges),
		Irreversible:  nonNil(report.Irreversible),
		Migrations:    nonNil(report.Migrations),
		RolledBack:    report.RolledBack,
	}
}

// conditionsOf renders the conditions the page shows.
func conditionsOf(conditions []metav1.Condition) []conditionView {
	views := make([]conditionView, 0, len(conditions))
	for _, condition := range conditions {
		views = append(views, conditionView{
			Type:    condition.Type,
			Status:  string(condition.Status),
			Reason:  condition.Reason,
			Message: condition.Message,
		})
	}
	return views
}

// nonNil keeps an empty list in the served value instead of a null.
func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

// declaredPermissions collects the capabilities the package declares for the
// window application an entry installs (APPSTORE-C-77). The application is the
// declared `App` of the entry's identity; duplicate names collapse and the
// declaration order is kept, so the same declaration always renders one list.
// The result is never nil: an entry without a declaration renders an empty set,
// not a missing value.
func declaredPermissions(apps []manifest.AppManifest, entryID string) []string {
	permissions := []string{}
	for _, app := range apps {
		if app.ID != entryID {
			continue
		}
		for _, permission := range app.Permissions {
			name := string(permission)
			if !slices.Contains(permissions, name) {
				permissions = append(permissions, name)
			}
		}
	}
	return permissions
}

// unresolved names a page reference this reader does not serve.
func unresolved(reference string) *controlplane.Error {
	return &controlplane.Error{
		Code:        controlplane.CodeInternal,
		Message:     "应用中心页的来源 " + reference + " 无法解析",
		Stage:       controlplane.StageRead,
		SideEffects: controlplane.SideEffectsNone,
	}
}
