CREATE TABLE exports(id bigserial PRIMARY KEY,owner bigint REFERENCES users ON DELETE CASCADE NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),expires timestamptz NOT NULL DEFAULT now()+interval '24 hours',profile jsonb,done boolean NOT NULL DEFAULT false,high_water bigint NOT NULL,cursor_id bigint NOT NULL DEFAULT 0,parts int NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX one_running_export ON exports(owner) WHERE NOT done;
CREATE TABLE export_parts(export_id bigint REFERENCES exports ON DELETE CASCADE,part int,payload jsonb NOT NULL,PRIMARY KEY(export_id,part));
