INSERT INTO users_permissions SELECT user_id,permission_id FROM user_roles JOIN role_permissions USING(role) ON CONFLICT DO NOTHING;
DROP TABLE user_roles,role_permissions,roles;
