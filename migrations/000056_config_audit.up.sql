CREATE TABLE configuration_history (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 actor bigint REFERENCES users ON DELETE SET NULL,
 source text NOT NULL, previous jsonb, current_value jsonb,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX configuration_age ON configuration_history(created_at);
CREATE FUNCTION record_config_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD IS DISTINCT FROM NEW THEN
  INSERT INTO configuration_history(actor,source,previous,current_value)
  VALUES(nullif(current_setting('corego.actor',true),'')::bigint,TG_TABLE_NAME,to_jsonb(OLD),to_jsonb(NEW));
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER limits_change AFTER INSERT OR UPDATE OR DELETE ON plan_limits FOR EACH ROW EXECUTE FUNCTION record_config_update();
CREATE TRIGGER feature_change AFTER INSERT OR UPDATE OR DELETE ON feature_controls FOR EACH ROW EXECUTE FUNCTION record_config_update();
CREATE TRIGGER coupon_change AFTER INSERT OR UPDATE OR DELETE ON checkout_coupons FOR EACH ROW EXECUTE FUNCTION record_config_update();
