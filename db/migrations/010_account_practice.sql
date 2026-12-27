-- A public profile is a dated observation. It certifies neither a submitted
-- problem ID nor continuous coverage of individual submissions.
CREATE TABLE account_practice (
    account_id bigint PRIMARY KEY REFERENCES oj_account,
    started_at timestamptz NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    origin text NOT NULL CHECK (origin IN ('standard','leader')),
    method text NOT NULL CHECK (method IN ('single','unanimous','complementary','consensus')),
    sources integer NOT NULL CHECK (sources > 0),
    usable integer NOT NULL CHECK (usable BETWEEN 1 AND sources),
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot)='object')
);

-- Do not attribute a previous holder's observations to a different UID.
CREATE FUNCTION clear_old_practice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM account_practice WHERE account_id=OLD.id;
    RETURN NEW;
END
$$;

CREATE TRIGGER clear_old_practice_after_binding AFTER UPDATE OF platform,external_key,member_id,verified_at,disabled_at ON oj_account
    FOR EACH ROW WHEN (NEW.verified_at IS NULL OR NEW.disabled_at IS NOT NULL
        OR OLD.external_key<>NEW.external_key OR OLD.platform<>NEW.platform OR OLD.member_id<>NEW.member_id)
    EXECUTE FUNCTION clear_old_practice();
