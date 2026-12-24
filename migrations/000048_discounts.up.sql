CREATE TABLE checkout_coupons(
 id bigserial PRIMARY KEY,
 code text UNIQUE NOT NULL CHECK (code ~ '^[A-Z0-9_-]{3,32}$'),
 discount text NOT NULL CHECK (discount ~ '^dsc_[a-zA-Z0-9]{1,60}$'),
 enabled boolean NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
