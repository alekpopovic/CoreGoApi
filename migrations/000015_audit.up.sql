CREATE TABLE audit_events(id bigserial PRIMARY KEY,actor bigint,method text,path text,status int,created_at timestamptz DEFAULT now());
CREATE INDEX audit_actor ON audit_events(actor,created_at DESC);
