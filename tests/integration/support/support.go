// Package support wires the appstore's page reader and the preview-confirm-v1
// instance action seams into the shell the way the host does. Page item
// references start with the package identity and pages.Router dispatches each
// item to the reader of the product that owns it (KOSD-C-22, KOSD-C-53), so
// every case reads the page over the served HTTP entry: an item no routed
// reader answers fails the read instead of showing a value the window could
// never receive.
package support

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/pkg/catalogue"
	"github.com/tsic404/kosd/pkg/change"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/instance"
	"github.com/tsic404/kosd/pkg/panel"
	"github.com/tsic404/kosd/pkg/reference"
	"github.com/tsic404/kosd/tests/integration/harness"

	"github.com/tsic404/kos-appstore/appcenter"
)

// Router returns the page-shell hook that routes app-center items to the product
// reader and wires the preview-confirm-v1 instance action seams the way the
// production process does, plus the call that connects the reader to the
// shell's catalogue once StartShell has built it.
func Router(cluster *harness.Cluster) (func(*panel.Config), func(*harness.Shell)) {
	late := &declarations{}
	reader := appcenter.NewReadings(catalogue.New(late, cluster.Dynamic), cluster.Dynamic, nil, nil)
	offers := newOffers()
	configure := func(config *panel.Config) {
		config.Products = append(config.Products, panel.Product{
			Identifier: appcenter.Identifier,
			Readings:   reader,
		})
		// The catalogue publishes the offer records and the process registers
		// the six v1 instance action routes; together with the page declaration
		// they decide the instance rows a negotiated read serves
		// (APPSTORE-C-87).
		config.Catalogue.Offers = offers
		config.InstanceActions = panel.AppCenterInstanceActions{Routes: instanceActionRoutes()}
		config.RowProjector = panel.AppCenterRowProjector{
			Source:     controlplane.NewClusterSource(cluster.Dynamic),
			Authorizer: identity.Authorizer{},
			Offers:     offers,
		}
	}
	bind := func(shell *harness.Shell) {
		late.source = shell.Registry
		// The catalogue sync, the row projection and the instance confirmations
		// order against the shell's own offer records (KOSD-C-141).
		offers.bind(identity.OfferLedger{Store: shell.Accounts.Store})
	}
	return configure, bind
}

// instanceActionRoutes names the six preview-confirm-v1 routes a process ready
// for the instance projection serves; the harness shell serves the page
// projection against the same readiness input (APPSTORE-C-87).
func instanceActionRoutes() map[string]bool {
	routes := map[string]bool{}
	for _, route := range extension.InstanceActionRoutePrototypes() {
		routes[route] = true
	}
	return routes
}

// offers keeps the catalogue offer records the row projector resolves the
// upgrade candidate from. Once the shell is bound it delegates to the shell's
// own offer ledger, so a confirmation orders against the same records the
// catalogue sync published (KOSD-C-141).
type offers struct {
	mu     sync.RWMutex
	ledger change.OfferStore
}

func newOffers() *offers { return &offers{} }

// bind switches the offer reads and writes to the shell's ledger.
func (o *offers) bind(ledger change.OfferStore) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ledger = ledger
}

func (o *offers) store() change.OfferStore {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.ledger
}

// Get implements change.OfferStore.
func (o *offers) Get(ctx context.Context, source, entry string) (*change.Offer, error) {
	if store := o.store(); store != nil {
		return store.Get(ctx, source, entry)
	}
	return nil, nil
}

// Put implements change.OfferStore.
func (o *offers) Put(ctx context.Context, offer change.Offer, now time.Time) error {
	if store := o.store(); store != nil {
		return store.Put(ctx, offer, now)
	}
	return nil
}

// Withdraw implements change.OfferStore.
func (o *offers) Withdraw(ctx context.Context, source, entry string, now time.Time) error {
	if store := o.store(); store != nil {
		return store.Withdraw(ctx, source, entry, now)
	}
	return change.ErrOfferNotPublished
}

// List implements change.OfferStore.
func (o *offers) List(ctx context.Context) ([]change.Offer, error) {
	if store := o.store(); store != nil {
		return store.List(ctx)
	}
	return nil, nil
}

// InstanceActions serves the preview-confirm-v1 instance routes behind the
// shell's account middleware, wired to the shell's offer and receipt ledgers
// and a test preview key ring the way the control-plane process wires them
// (APPSTORE-C-84, KOSD-C-140, KOSD-C-141).
func InstanceActions(t *testing.T, cluster *harness.Cluster, shell *harness.Shell) *harness.HTTP {
	t.Helper()
	ring, err := json.Marshal(map[string]any{
		"active": "test-key",
		"keys": map[string]string{
			"test-key": base64.StdEncoding.EncodeToString(make([]byte, 32)),
		},
		"retiring":     map[string]any{},
		"lastRotation": nil,
	})
	if err != nil {
		t.Fatalf("encode the preview key ring: %v", err)
	}
	if _, err := cluster.Kube.CoreV1().Secrets(api.SystemNamespace).Create(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: instance.PreviewKeysSecretName},
		Data:       map[string][]byte{instance.PreviewKeysDataKey: ring},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("provision the preview key ring: %v", err)
	}
	service := instance.New(instance.Config{
		Source:       controlplane.NewClusterSource(cluster.Dynamic),
		Authorizer:   identity.Authorizer{},
		Receipts:     identity.ReceiptLedger{Store: shell.Accounts.Store},
		Offers:       identity.OfferLedger{Store: shell.Accounts.Store},
		Terminal:     &reference.MemoryTerminal{},
		PreviewRefs:  instance.NewPreviewRefs(instance.ClusterPreviewKeys{Kube: cluster.Kube, Namespace: api.SystemNamespace}, api.SystemNamespace, nil),
		Dynamic:      cluster.Dynamic,
		Installation: api.SystemNamespace,
	})
	server := httptest.NewServer(shell.Accounts.API.Handler(instance.NewAPI(service).Handler()))
	t.Cleanup(server.Close)
	return &harness.HTTP{URL: server.URL}
}

// declarations forwards the catalogue projection to the shell registry. The
// reader is built before StartShell and reads only after bind, so the product
// reader and the page shell share one registry.
type declarations struct {
	source catalogue.Declarations
}

// CatalogueSources implements catalogue.Declarations.
func (d *declarations) CatalogueSources() []extension.CatalogueSource {
	if d.source == nil {
		return nil
	}
	return d.source.CatalogueSources()
}

// Capabilities implements catalogue.Declarations.
func (d *declarations) Capabilities() []extension.Capability {
	if d.source == nil {
		return nil
	}
	return d.source.Capabilities()
}

// Entries reads the served app-center page and returns the entries item's value
// as the window receives it.
func Entries(t *testing.T, shell *harness.Shell, token string) []map[string]any {
	t.Helper()
	return itemValue(t, shell, token, appcenter.EntriesItem)
}

// Upgrades reads the served app-center page and returns the upgrades item's
// value as the window receives it.
func Upgrades(t *testing.T, shell *harness.Shell, token string) []map[string]any {
	t.Helper()
	return itemValue(t, shell, token, appcenter.UpgradesItem)
}

// Installed reads the served app-center page and returns the installed item's
// value as the window receives it.
func Installed(t *testing.T, shell *harness.Shell, token string) []map[string]any {
	t.Helper()
	return itemValue(t, shell, token, appcenter.InstalledItem)
}

// InstalledRow reads the served app-center page and returns the projected row
// value of one installed application: the value the program-management row
// renders, carrying the shell's bound entry and links (APPSTORE-C-87).
func InstalledRow(t *testing.T, shell *harness.Shell, token, name string) map[string]any {
	t.Helper()
	item := itemOf(t, Page(t, shell, token, appcenter.PageID), appcenter.InstalledItem)
	rows, _ := item["rows"].([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		value, _ := row["value"].(map[string]any)
		if harness.String(value, "name") == name {
			return value
		}
	}
	t.Fatalf("the served page carries no installed row %q: %v", name, item)
	return nil
}

// Offer returns one entry inside the served entries value.
func Offer(t *testing.T, shell *harness.Shell, token, id string) map[string]any {
	t.Helper()
	for _, offer := range Entries(t, shell, token) {
		if harness.String(offer, "id") == id {
			return offer
		}
	}
	t.Fatalf("the served page carries no entry %q", id)
	return nil
}

// Page reads one page as the console shell receives it: with the
// preview-confirm-v1 negotiation header the shell sends on every page read.
func Page(t *testing.T, shell *harness.Shell, token, id string) map[string]any {
	t.Helper()
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		controlplane.InstanceActionProtocolHeader: controlplane.InstanceActionProtocolV1,
	}
	status, body := shell.Accounts.HTTP.Call(t, http.MethodGet, "/api/v1/pages/"+id, nil, headers)
	if status != http.StatusOK {
		t.Fatalf("read page %s = %d %v", id, status, body)
	}
	return body
}

// itemOf returns one item of a served page.
func itemOf(t *testing.T, page map[string]any, id string) map[string]any {
	t.Helper()
	for _, item := range harness.Items(t, page) {
		if harness.String(item, "id") == id {
			return item
		}
	}
	t.Fatalf("the served page has no item %q: %v", id, page)
	return nil
}

// itemValue reads one served item's value.
func itemValue(t *testing.T, shell *harness.Shell, token, id string) []map[string]any {
	t.Helper()
	return objects(t, itemOf(t, Page(t, shell, token, appcenter.PageID), id)["value"], id)
}

// objects decodes one served item value.
func objects(t *testing.T, value any, id string) []map[string]any {
	t.Helper()
	listed, ok := value.([]any)
	if !ok {
		t.Fatalf("item %q carries no list: %v", id, value)
	}
	values := make([]map[string]any, 0, len(listed))
	for _, raw := range listed {
		entry, _ := raw.(map[string]any)
		values = append(values, entry)
	}
	return values
}
