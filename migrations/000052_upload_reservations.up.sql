CREATE TABLE upload_reservations (
 object_id text PRIMARY KEY,
 owner_id bigint NOT NULL,
 staging boolean NOT NULL,
 consumed boolean NOT NULL DEFAULT false,
 due timestamptz NOT NULL DEFAULT now()+interval '1 hour'
);
CREATE INDEX abandoned_uploads ON upload_reservations(due);
