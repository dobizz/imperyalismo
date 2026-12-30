package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// The states of a checkout. The database accepts no others.
const (
	CheckoutOpen      = "open"      // the player has not paid
	CheckoutPending   = "pending"   // paid, but the provider does not call it final yet
	CheckoutPaid      = "paid"      // became a subscription or purchase, which carries the state from here on
	CheckoutUnderpaid = "underpaid" // final, but less than the price
	CheckoutMismatch  = "mismatch"  // final, but not what we sold
	CheckoutFailed    = "failed"    // the payment was refused
	CheckoutExpired   = "expired"   // nobody paid in time
)

// ErrStale reports that a newer result was stored in the meantime. Read the state again.
var ErrStale = errors.New("a newer result was stored")

// ErrBusy reports that the money for another checkout of the same player is being taken.
var ErrBusy = errors.New("another payment of the player is being taken")

// Checkout is one attempt to sell something to a player.
type Checkout struct {
	ID string
	// User is empty once the account is deleted.
	User     UserID
	Provider string
	// Ref is the provider's ID of the payment or subscription, or empty until it answers.
	Ref     string
	Product string
	// Plan is the provider's ID of a recurring plan, or empty for a single payment.
	Plan        string
	AmountMinor int64
	Currency    string
	// ApproveURL is the provider's page where the player pays.
	ApproveURL string
	Status     string
	// Duplicate means that it sells what another sale gives already. That never changes back.
	Duplicate bool
	// Version grows with every stored result.
	Version   int64
	CreatedAt time.Time
}

const checkoutColumns = `c.id, coalesce(c.user_id::text, ''), c.provider, coalesce(c.provider_ref, ''),
	c.product_key, coalesce(c.plan_ref, ''), c.amount_minor, c.currency, coalesce(c.approve_url, ''),
	c.status, c.duplicate_at IS NOT NULL, c.version, c.created_at`

func scanCheckout(row pgx.Row) (Checkout, error) {
	var c Checkout
	err := row.Scan(&c.ID, &c.User, &c.Provider, &c.Ref, &c.Product, &c.Plan, &c.AmountMinor, &c.Currency,
		&c.ApproveURL, &c.Status, &c.Duplicate, &c.Version, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return c, err
}

// CurrentCheckout returns the checkout to which a player who wants to buy something is sent. That is the one from before, if it is
// for the same sale, unpaid and started after since. Otherwise it stores a new one, before the provider hears of it, which
// takes the place of the one before. If that one is still unpaid it is returned as well, because its page may still be open.
//
// Calls at the same moment, also on several servers, all return the same checkout. Its ApproveURL is empty until one of them
// has attached the answer of the provider.
func (s *Store) CurrentCheckout(ctx context.Context, c Checkout, since, now, checkAt time.Time) (current Checkout, replaced *Checkout, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBuyer(ctx, tx, c.User); err != nil {
			return err
		}
		before, err := scanCheckout(tx.QueryRow(ctx, `
			SELECT `+checkoutColumns+` FROM checkouts c
			WHERE c.user_id = $1 AND c.product_key = $2 AND c.replaced_at IS NULL
			FOR NO KEY UPDATE`, c.User, c.Product))
		switch {
		case errors.Is(err, ErrNotFound):
		case err != nil:
			return err
		case before.Status == CheckoutOpen && before.CreatedAt.After(since) && before.Provider == c.Provider && before.Plan == c.Plan &&
			before.AmountMinor == c.AmountMinor && before.Currency == c.Currency:
			current = before
			return nil
		default:
			if _, err := tx.Exec(ctx, `UPDATE checkouts SET replaced_at = $2 WHERE id = $1`, before.ID, now); err != nil {
				return err
			}
			if before.Status == CheckoutOpen {
				replaced = &before
			}
		}
		// The unique index checkouts_current_idx refuses a second one, whatever goes wrong above.
		current, err = scanCheckout(tx.QueryRow(ctx, `
			INSERT INTO checkouts AS c (user_id, provider, product_key, plan_ref, amount_minor, currency, created_at, next_check_at)
			VALUES ($1, $2, $3, nullif($4, ''), $5, $6, $7, $8)
			RETURNING `+checkoutColumns, c.User, c.Provider, c.Product, c.Plan, c.AmountMinor, c.Currency, now, checkAt))
		return err
	})
	if err != nil {
		return Checkout{}, nil, wrap("get current checkout", err)
	}
	return current, replaced, nil
}

// lockBuyer makes everything that is decided about the sales to one player happen one after the other. It comes before the
// lock on any checkout. A deleted account has nothing to lock.
func lockBuyer(ctx context.Context, tx pgx.Tx, user UserID) error {
	_, err := tx.Exec(ctx, `SELECT FROM users WHERE id = nullif($1, '')::uuid FOR NO KEY UPDATE`, string(user))
	return err
}

// OpenCheckouts returns the newest other checkouts of the same product and player that are unpaid but known to the provider.
func (s *Store) OpenCheckouts(ctx context.Context, than Checkout, limit int) ([]Checkout, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+checkoutColumns+` FROM checkouts c
		WHERE c.user_id = nullif($1, '')::uuid AND c.product_key = $2 AND c.id <> $3 AND c.status = 'open' AND c.provider_ref IS NOT NULL
		ORDER BY c.created_at DESC, c.id DESC LIMIT $4`, string(than.User), than.Product, than.ID, limit)
	if err != nil {
		return nil, wrap("list open checkouts", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Checkout, error) { return scanCheckout(row) })
	return list, wrap("list open checkouts", err)
}

// ClaimCapture reserves the right to take the money for a checkout, and returns it as it is afterwards. Only one checkout of a
// player has that right at a time, so whoever has it sees everything that was bought before. It ends when a result is stored
// for the checkout, or at the latest when it began before lapsed.
//
// It returns ErrBusy while another checkout has the right, and ErrStale if this one or its player has changed.
func (s *Store) ClaimCapture(ctx context.Context, c Checkout, now, checkAt, lapsed time.Time) (Checkout, error) {
	var claimed Checkout
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBuyer(ctx, tx, c.User); err != nil {
			return err
		}
		var busy bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM checkouts WHERE user_id = nullif($1, '')::uuid AND id <> $2 AND capture_at > $3)`,
			string(c.User), c.ID, lapsed).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return ErrBusy
		}
		var err error
		claimed, err = change(ctx, tx, c, `capture_at = $3, next_check_at = $4`, now, checkAt)
		return err
	})
	return claimed, wrap("claim capture", err)
}

// MarkDuplicate records that a checkout sells what another sale gives already, and returns it as it is afterwards. It is due
// for a check at checkAt. It returns ErrStale if the checkout has changed.
func (s *Store) MarkDuplicate(ctx context.Context, c Checkout, now, checkAt time.Time) (Checkout, error) {
	marked, err := change(ctx, s.pool, c, `duplicate_at = coalesce(duplicate_at, $3), next_check_at = $4`, now, checkAt)
	return marked, wrap("mark duplicate", err)
}

type rower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// change sets columns of a checkout that nobody has changed since it was loaded. The values are $3 and later.
func change(ctx context.Context, db rower, c Checkout, set string, values ...any) (Checkout, error) {
	changed, err := scanCheckout(db.QueryRow(ctx, `
		UPDATE checkouts c SET `+set+`, version = version + 1
		WHERE id = $1 AND version = $2
		RETURNING `+checkoutColumns, append([]any{c.ID, c.Version}, values...)...))
	if errors.Is(err, ErrNotFound) {
		err = ErrStale
	}
	return changed, err
}

// AttachCheckout records what the provider calls a checkout and, if known, where the player pays.
// It returns ErrNotFound if the checkout already belongs to another payment.
func (s *Store) AttachCheckout(ctx context.Context, id, ref, approveURL string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE checkouts SET provider_ref = $2, approve_url = coalesce(nullif($3, ''), approve_url)
		WHERE id = $1 AND (provider_ref IS NULL OR provider_ref = $2)`, id, ref, approveURL)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return wrap("attach checkout", err)
}

// Checkout returns a checkout, or ErrNotFound.
func (s *Store) Checkout(ctx context.Context, id string) (Checkout, error) {
	c, err := scanCheckout(s.pool.QueryRow(ctx, `SELECT `+checkoutColumns+` FROM checkouts c WHERE c.id = $1`, id))
	return c, wrap("get checkout", err)
}

// CheckoutByRef returns the checkout that the provider knows as ref, or ErrNotFound.
func (s *Store) CheckoutByRef(ctx context.Context, provider, ref string) (Checkout, error) {
	c, err := scanCheckout(s.pool.QueryRow(ctx, `
		SELECT `+checkoutColumns+` FROM checkouts c WHERE c.provider = $1 AND c.provider_ref = $2`, provider, ref))
	return c, wrap("get checkout", err)
}

// Sale is a checkout together with what became of it.
type Sale struct {
	Checkout
	// Source is what the entitlements of the sale name, or empty as long as it is not paid.
	Source string
	// State is that of the subscription or purchase, or empty as long as it is not paid.
	State string
	// StartsAt is when the time of a single payment begins, or the zero time.
	StartsAt time.Time
	// PaidUntil is the end of what was paid for, or the zero time if that lasts for ever or nothing was paid.
	PaidUntil time.Time
}

// SalesTo returns what was sold to a player, the newest first. Attempts to pay that came to nothing are left out if they
// began before since.
func (s *Store) SalesTo(ctx context.Context, user UserID, since time.Time) ([]Sale, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.provider, c.product_key, coalesce(c.plan_ref, ''), c.amount_minor, c.currency, c.status, c.duplicate_at IS NOT NULL, c.created_at,
			coalesce('subscription:' || b.id, 'purchase:' || p.id, ''), coalesce(b.status, p.status, ''),
			p.starts_at, coalesce(b.current_period_end, p.ends_at)
		FROM checkouts c
		LEFT JOIN subscriptions b ON b.checkout_id = c.id
		LEFT JOIN purchases p ON p.checkout_id = c.id
		WHERE c.user_id = $1 AND (c.created_at >= $2 OR c.status NOT IN ('open', 'failed', 'expired'))
		ORDER BY c.created_at DESC, c.id DESC`, user, since)
	if err != nil {
		return nil, wrap("list sales", err)
	}
	sales, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Sale, error) {
		sale := Sale{Checkout: Checkout{User: user}}
		var starts, until *time.Time
		err := row.Scan(&sale.ID, &sale.Provider, &sale.Product, &sale.Plan, &sale.AmountMinor, &sale.Currency, &sale.Status,
			&sale.Duplicate, &sale.CreatedAt, &sale.Source, &sale.State, &starts, &until)
		sale.StartsAt, sale.PaidUntil = orZero(starts), orZero(until)
		return sale, err
	})
	return sales, wrap("list sales", err)
}

// ClaimCheckouts returns checkouts whose state should be read again, longest waiting first. Each
// call gets different ones: one that gets no result is due again at retryAt.
func (s *Store) ClaimCheckouts(ctx context.Context, providers []string, now, retryAt time.Time, limit int) ([]Checkout, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE checkouts c SET next_check_at = $3
		FROM (
			SELECT id FROM checkouts
			WHERE next_check_at <= $2 AND provider = ANY($1)
			ORDER BY next_check_at LIMIT $4
			FOR UPDATE SKIP LOCKED
		) due
		WHERE c.id = due.id
		RETURNING `+checkoutColumns, providers, now, retryAt, limit)
	if err != nil {
		return nil, wrap("claim checkouts", err)
	}
	checkouts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Checkout, error) { return scanCheckout(row) })
	return checkouts, wrap("claim checkouts", err)
}

// Settlement is the result of reading a checkout's state from the provider.
type Settlement struct {
	// Checkout is the one whose state was read, as it was before reading.
	Checkout Checkout
	Status   string
	// ProviderStatus is the provider's own word for the state.
	ProviderStatus string
	ReadAt         time.Time
	// NextCheck is the zero time if nothing can change any more.
	NextCheck time.Time

	// At most one of these is set, and only once the sale is final.
	Subscription *Subscription
	Purchase     *Purchase

	// Grants are what the sale gives until it ends. Revoke takes back everything it gave instead.
	Grants []Grant
	Revoke bool
}

// Subscription is the current state of a recurring sale.
type Subscription struct {
	Status    string
	PeriodEnd time.Time
}

// Purchase is the current state of a single payment.
type Purchase struct {
	Status string
	// Months and Days are the length of the period it buys. Without either it lasts for ever.
	Months, Days int
}

// Grant is one entitlement that a sale gives.
type Grant struct {
	Key string
	// Item says which cosmetic, and is empty for every other key.
	Item string
	// Grace is how long it lasts after the end of what was paid for.
	Grace time.Duration
}

// Settle stores a settlement and everything that follows from it, or nothing. It returns ErrStale
// if another result was stored since the checkout was loaded, because this one may then be older.
func (s *Store) Settle(ctx context.Context, r Settlement) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return settle(ctx, tx, r) })
	return wrap("settle checkout", err)
}

func settle(ctx context.Context, tx pgx.Tx, r Settlement) error {
	if err := lockBuyer(ctx, tx, r.Checkout.User); err != nil {
		return err
	}
	// This also locks the row, so settlements of one checkout happen one after the other.
	c, err := change(ctx, tx, r.Checkout, `status = $3, provider_status = $4, read_at = $5, next_check_at = $6, capture_at = NULL`,
		r.Status, r.ProviderStatus, r.ReadAt, optional(r.NextCheck))
	if err != nil {
		return err
	}
	var source string
	var starts time.Time
	var ends *time.Time
	switch {
	case r.Subscription != nil:
		starts, ends = r.ReadAt, &r.Subscription.PeriodEnd
		source, err = saveSubscription(ctx, tx, c, *r.Subscription, r.ReadAt)
	case r.Purchase != nil:
		source, starts, ends, err = savePurchase(ctx, tx, c, *r.Purchase, r.ReadAt)
	default:
		return nil
	}
	if err != nil || c.User == "" {
		return err
	}
	if r.Revoke {
		_, err = tx.Exec(ctx, `
			UPDATE entitlements SET revoked_at = $3
			WHERE user_id = $1 AND source = $2 AND revoked_at IS NULL`, c.User, source, r.ReadAt)
		return err
	}
	for _, g := range r.Grants {
		until := ends
		if ends != nil {
			until = new(ends.Add(g.Grace))
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO entitlements (user_id, key, item_key, source, starts_at, ends_at)
			VALUES ($1, $2, nullif($3, ''), $4, $5, $6)
			ON CONFLICT (user_id, key, item_key, source) DO UPDATE
			SET ends_at = excluded.ends_at, revoked_at = NULL`, c.User, g.Key, g.Item, source, starts, until); err != nil {
			return err
		}
	}
	return nil
}

func saveSubscription(ctx context.Context, tx pgx.Tx, c Checkout, sub Subscription, now time.Time) (source string, err error) {
	err = tx.QueryRow(ctx, `
		INSERT INTO subscriptions (checkout_id, user_id, provider, provider_ref, plan_key, status, current_period_end, updated_at)
		VALUES ($1, nullif($2, '')::uuid, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (checkout_id) DO UPDATE
		SET status = excluded.status, current_period_end = excluded.current_period_end, updated_at = excluded.updated_at
		RETURNING 'subscription:' || id`,
		c.ID, string(c.User), c.Provider, c.Ref, c.Product, sub.Status, sub.PeriodEnd, now).Scan(&source)
	return source, err
}

func savePurchase(ctx context.Context, tx pgx.Tx, c Checkout, p Purchase, now time.Time) (source string, starts time.Time, ends *time.Time, err error) {
	starts = now
	if p.Months != 0 || p.Days != 0 {
		// A renewal before the end adds to the time left. The lock on the player makes two renewals that settle
		// together follow each other instead of overlapping.
		if err = tx.QueryRow(ctx, `
			SELECT greatest($3::timestamptz, max(ends_at)) FROM purchases
			WHERE user_id = nullif($1, '')::uuid AND product_key = $2 AND status = 'paid'`,
			string(c.User), c.Product, now).Scan(&starts); err != nil {
			return "", starts, nil, err
		}
		end := starts.AddDate(0, p.Months, p.Days)
		ends = &end
	}
	// The period is fixed by the first settlement; later ones change only the status.
	err = tx.QueryRow(ctx, `
		INSERT INTO purchases (checkout_id, user_id, provider, provider_ref, product_key, amount_minor, currency,
			status, starts_at, ends_at, created_at, updated_at)
		VALUES ($1, nullif($2, '')::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)
		ON CONFLICT (checkout_id) DO UPDATE SET status = excluded.status, updated_at = excluded.updated_at
		RETURNING 'purchase:' || id, starts_at, ends_at`,
		c.ID, string(c.User), c.Provider, c.Ref, c.Product, c.AmountMinor, c.Currency, p.Status, starts, ends, now).
		Scan(&source, &starts, &ends)
	return source, starts, ends, err
}

// optional returns nil for the zero time, which PostgreSQL stores as NULL.
func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func orZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
