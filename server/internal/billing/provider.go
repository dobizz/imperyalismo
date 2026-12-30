package billing

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Errors that a Provider returns. Any other error means that the provider cannot be asked right now.
var (
	// ErrForged reports a notification that the provider did not send.
	ErrForged = errors.New("the notification is not genuine")
	// ErrUnknownPayment reports a payment that the provider does not know, or no longer.
	ErrUnknownPayment = errors.New("the provider does not know this payment")
	// ErrUnsupported reports a sale that this provider cannot make.
	ErrUnsupported = errors.New("not supported by this provider")
)

// Provider is an adapter for one payment company. It only translates: it creates a checkout, checks
// that a notification is genuine and reads the current state. It never decides what a player gets.
type Provider interface {
	// Name is the value of the provider column. It never changes.
	Name() string
	// Title is what players call the company.
	Title() string
	Capabilities() Capabilities
	// Checkout prepares a payment and returns the page where the player makes it.
	Checkout(ctx context.Context, order Order) (Started, error)
	// Verify checks that the provider sent a notification and says which payment it is about.
	Verify(ctx context.Context, header http.Header, body []byte) (Event, error)
	// Read returns the state of a payment as the provider sees it now.
	Read(ctx context.Context, ref Ref) (State, error)
	// Capture takes a payment that Read called Approved. The caller reads the state again
	// afterwards, so a payment that was refused or already taken is not an error.
	Capture(ctx context.Context, ref Ref) error
	// Close makes sure that nobody can pay on a page any more on which nobody has paid. It changes nothing about a payment that
	// the player has agreed to. A provider that cannot do it does nothing, so the caller must cope with a page that is paid
	// anyway.
	Close(ctx context.Context, ref Ref) error
	// Cancel stops a recurring payment from ever charging again. The time already paid for stays.
	// One that has already ended, or a single payment, is not an error.
	Cancel(ctx context.Context, ref Ref) error
}

// Capabilities says what a provider can do.
type Capabilities struct {
	// Recurring means that the provider charges again by itself.
	Recurring bool
	// Single means that it takes one payment, which can buy a fixed period or something for ever.
	Single bool
	// Refunds means that money can go back through the provider. Without it support has to repay by
	// hand, and the state never becomes Refunded by itself.
	Refunds bool
}

// Money is a whole number of minor units, such as cents, of an ISO 4217 currency.
type Money struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

// Order is what a provider needs to know to take a payment.
type Order struct {
	// Checkout is our ID, a UUID. The provider has to keep it with the payment and return it in
	// State, and should use it to refuse a second payment for the same order.
	Checkout string
	// Title is what the player sees on the payment page.
	Title string
	Price Money
	// Plan is the provider's ID of a recurring plan, or empty for a single payment.
	Plan string
	// ReturnURL and CancelURL are where the browser goes afterwards. Arriving there proves nothing.
	ReturnURL, CancelURL string
}

// Started is a payment that waits for the player.
type Started struct {
	// Ref is the provider's ID.
	Ref string
	// URL is the provider's page where the player pays.
	URL string
}

// Ref names a payment or subscription at the provider.
type Ref struct {
	ID        string
	Recurring bool
}

// Event is a genuine notification. It is only a hint to read the state of a payment.
type Event struct {
	// ID is the same for every copy of the notification.
	ID string
	// Hint is empty if the notification is not about a payment.
	Hint Hint
}

// Hint says which payment a notification is about. Either field may be missing. It is stored, so it
// must never hold anything about the payer.
type Hint struct {
	// Ref is the provider's ID, as in Started.
	Ref string `json:"ref,omitempty"`
	// Checkout is our ID, as in Order.
	Checkout string `json:"checkout,omitempty"`
}

// Status is how far a payment is.
type Status string

// The states of a payment. A subscription that has never been paid is Waiting, Pending or Expired.
const (
	Waiting  Status = "waiting"  // the player has not paid
	Approved Status = "approved" // the player agreed, and Capture takes the money
	Pending  Status = "pending"  // paid, but not final
	Paid     Status = "paid"     // final; a subscription will renew
	PastDue  Status = "past_due" // a subscription whose renewal failed
	Canceled Status = "canceled" // a subscription that will not renew
	Failed   Status = "failed"   // the payment was refused
	Expired  Status = "expired"  // nobody paid in time
)

// Reversal says whether the newest payment went back to the player.
type Reversal string

// The kinds of reversal.
const (
	NotReversed Reversal = ""
	Refunded    Reversal = "refunded"
	Disputed    Reversal = "disputed" // and not decided in our favour yet
)

// State is what the provider says about a payment at one moment.
type State struct {
	Status   Status
	Reversal Reversal
	// Raw is the provider's own word for the state, for support.
	Raw string
	// Checkout is our ID, as the provider kept it.
	Checkout string
	// Plan is the provider's ID of the recurring plan, or empty for a single payment.
	Plan string
	// Problem says why this cannot be what we sold, although the other fields look right.
	Problem string
	// Amount is what was asked, or what was paid once there is a payment. For a subscription it is
	// the newest payment.
	Amount Money
	// PaidAt is when the newest payment was made, or the zero time.
	PaidAt time.Time
	// RenewsAt is when a subscription that is Paid renews, or the zero time if that is unknown.
	RenewsAt time.Time
}
