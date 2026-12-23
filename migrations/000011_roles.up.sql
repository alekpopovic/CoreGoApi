CREATE TABLE roles(name text PRIMARY KEY);
CREATE TABLE role_permissions(role text REFERENCES roles ON DELETE CASCADE,permission_id bigint REFERENCES permissions ON DELETE CASCADE,PRIMARY KEY(role,permission_id));
CREATE TABLE user_roles(user_id bigint REFERENCES users ON DELETE CASCADE,role text REFERENCES roles ON DELETE CASCADE,PRIMARY KEY(user_id,role));
INSERT INTO roles VALUES ('reader'),('editor'),('admin'),('superadmin');
INSERT INTO role_permissions SELECT name,id FROM roles CROSS JOIN permissions WHERE name IN ('admin','superadmin') OR code='movies:read' OR (name='editor' AND code='movies:write');
