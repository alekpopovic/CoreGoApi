ALTER TABLE invitations ADD COLUMN id bigserial UNIQUE;
CREATE TABLE org_roles(org_id bigint REFERENCES organizations ON DELETE CASCADE,name text,can_write boolean NOT NULL,PRIMARY KEY(org_id,name));
ALTER TABLE members ADD COLUMN custom_role text, ADD FOREIGN KEY(org_id,custom_role) REFERENCES org_roles;
CREATE TABLE org_events(id bigserial PRIMARY KEY,org_id bigint REFERENCES organizations ON DELETE CASCADE,actor bigint,action text NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX org_events_order ON org_events(org_id,id);
