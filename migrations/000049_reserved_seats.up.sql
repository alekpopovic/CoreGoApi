ALTER TABLE checkout_scopes ADD COLUMN seats integer CHECK(seats BETWEEN 1 AND 1000);
