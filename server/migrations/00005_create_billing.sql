-- What was offered, what the payment providers told us, and what was bought.
-- See docs/design/database.md and docs/decisions/0001-payment-provider.md.

-- +goose Up
-- Written before the provider hears of the sale. Its id travels with the payment, so an answer or
-- notification always leads back to the player. Prices are those shown at the time.
CREATE TABLE checkouts (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id          uuid REFERENCES users (id) ON DELETE SET NULL,
  provider         text NOT NULL CHECK (provider <> ''),
  provider_ref     text CHECK (provider_ref <> ''),                -- NULL until the provider answers
  product_key      text NOT NULL,
  plan_ref         text CHECK (plan_ref <> ''),                    -- the provider's plan; NULL for a single payment
  amount_minor     bigint NOT NULL CHECK (amount_minor > 0),
  currency         char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  approve_url      text,                                           -- hosted page where the player pays
  status           text NOT NULL DEFAULT 'open'
                   CHECK (status IN ('open', 'pending', 'paid', 'underpaid', 'mismatch', 'failed', 'expired')),
  provider_status  text,                                           -- the provider's own word, as last read
  read_at          timestamptz,                                    -- when it was last read
  version          bigint NOT NULL DEFAULT 0,                      -- grows with each result; stops an older one winning
  next_check_at    timestamptz,                                    -- NULL when nothing can change any more
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_ref)
);
CREATE INDEX checkouts_user_idx ON checkouts (user_id, created_at DESC);
CREATE INDEX checkouts_check_idx ON checkouts (next_check_at) WHERE next_check_at IS NOT NULL;

-- Provider events are stored first and processed once.
CREATE TABLE billing_events (
  provider         text NOT NULL CHECK (provider <> ''),
  event_id         text NOT NULL CHECK (event_id <> ''),
  payload          jsonb NOT NULL,                                 -- which payment it is about, never the payer's details
  received_at      timestamptz NOT NULL DEFAULT now(),
  processed_at     timestamptz,
  next_attempt_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, event_id)
);
CREATE INDEX billing_events_open_idx ON billing_events (next_attempt_at) WHERE processed_at IS NULL;

CREATE TABLE subscriptions (
  id                  uuid PRIMARY KEY DEFAULT uuidv7(),
  checkout_id         uuid NOT NULL UNIQUE REFERENCES checkouts (id),
  user_id             uuid REFERENCES users (id) ON DELETE SET NULL,
  provider            text NOT NULL,
  provider_ref        text NOT NULL,
  plan_key            text NOT NULL,
  status              text NOT NULL CHECK (status IN ('trialing', 'active', 'past_due', 'canceled')),
  current_period_end  timestamptz NOT NULL,
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_ref)
);
CREATE INDEX subscriptions_user_idx ON subscriptions (user_id);

-- Single payments that became final. One can buy a fixed period or something for ever.
CREATE TABLE purchases (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  checkout_id   uuid NOT NULL UNIQUE REFERENCES checkouts (id),
  user_id       uuid REFERENCES users (id) ON DELETE SET NULL,
  provider      text NOT NULL,
  provider_ref  text NOT NULL,
  product_key   text NOT NULL,
  amount_minor  bigint NOT NULL CHECK (amount_minor >= 0),
  currency      char(3) NOT NULL,
  status        text NOT NULL CHECK (status IN ('paid', 'refunded', 'disputed')),
  starts_at     timestamptz NOT NULL,
  ends_at       timestamptz CHECK (ends_at > starts_at),           -- NULL means for ever
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_ref)
);
CREATE INDEX purchases_user_idx ON purchases (user_id);

-- +goose Down
DROP TABLE purchases;
DROP TABLE subscriptions;
DROP TABLE billing_events;
DROP TABLE checkouts;
