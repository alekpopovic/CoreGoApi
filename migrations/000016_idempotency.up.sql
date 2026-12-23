CREATE TABLE movie_requests(user_id bigint REFERENCES users ON DELETE CASCADE,key text,body bytea,response jsonb,created_at timestamptz DEFAULT now(),PRIMARY KEY(user_id,key));
