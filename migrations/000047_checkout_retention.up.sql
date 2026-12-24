ALTER TABLE checkout_scopes ADD COLUMN retired_at timestamptz, ADD COLUMN requested_trial boolean NOT NULL DEFAULT false;
CREATE INDEX checkout_retired ON checkout_scopes(retired_at) WHERE retired_at IS NOT NULL;
CREATE INDEX checkout_by_account ON checkout_scopes(reference,organization);
CREATE INDEX checkout_expiry ON billing_accounts(reserved_until) WHERE reserved_until IS NOT NULL;
