CREATE TABLE movie_revision(singleton boolean PRIMARY KEY CHECK(singleton), revision uuid NOT NULL);
INSERT INTO movie_revision VALUES(true,gen_random_uuid());
CREATE FUNCTION bump_movie_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE movie_revision SET revision=gen_random_uuid();
 RETURN NULL;
END
$$;
CREATE TRIGGER movie_changes AFTER INSERT OR DELETE OR UPDATE OR TRUNCATE ON movies
 FOR EACH STATEMENT EXECUTE FUNCTION bump_movie_revision();
