package providertest

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/billing"
)

func fullFixture() Fixture {
	fx := Default()
	fx.Checkout = true
	return fx
}

func TestFullyAdvertisingFakePasses(t *testing.T) {
	Run(t, func(*testing.T) billing.Provider { return fake{} }, fullFixture())
}

func TestSuiteCatchesAdvertisedButUnsupported(t *testing.T) {
	if err := advertised(brokenPortal{}, fullFixture()); err == nil {
		t.Fatal("advertised PortalSession returning ErrUnsupported must fail the suite")
	}
}

func TestSuiteCatchesMissingCheckoutWhenOffered(t *testing.T) {
	if err := advertised(noCheckout{}, fullFixture()); err == nil {
		t.Fatal("an offered checkout returning ErrUnsupported must fail the suite")
	}
}

func TestSuiteCatchesIgnoredCancelledContext(t *testing.T) {
	if err := cancelled(fake{ignoreCtx: true}, fullFixture()); err == nil {
		t.Fatal("an adapter that ignores a cancelled context must fail the suite")
	}
}

func TestSuiteCatchesUnadvertisedButWorking(t *testing.T) {
	if err := unadvertised(hidden{}, fullFixture()); err == nil {
		t.Fatal("an operation that works without being advertised must fail the suite")
	}
}

type noCheckout struct{ fake }

func (noCheckout) CreateCheckout(context.Context, billing.CheckoutInput) (billing.RedirectURL, error) {
	return "", billing.ErrUnsupported
}

// hidden implements portal but does not advertise it.
type hidden struct{ fake }

func (hidden) Capabilities() billing.Capabilities { return billing.Capabilities{} }
