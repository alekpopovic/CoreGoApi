ALTER TABLE api_keys ADD COLUMN scope text NOT NULL DEFAULT 'read' CHECK(scope IN ('read','list','details'));
