-- A pairing code is exchanged once for an upload-only key. Neither
-- plaintext secrets nor any third-party credentials are stored here.
CREATE TABLE luogu_device (
    account_id bigint PRIMARY KEY REFERENCES oj_account,
    secret_hash bytea NOT NULL UNIQUE CHECK (octet_length(secret_hash)=32),
    paired_at timestamptz,
    expires_at timestamptz NOT NULL,
    last_upload_at timestamptz
);

-- Untrusted device observations are not confirmed submissions. A binding
-- owns its own namespace so it cannot reserve someone else's submission ID.
CREATE TABLE luogu_observation (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES oj_account,
    external_id text NOT NULL CHECK (external_id ~ '^[1-9][0-9]{0,18}$'),
    problem_key text NOT NULL,
    submitted_at timestamptz NOT NULL,
    mode text NOT NULL CHECK (mode IN ('practice','contest','virtual','unofficial')),
    verdict text NOT NULL CHECK (verdict IN ('PENDING','AC','WA','TLE','MLE','RE','CE','OLE','PE','PARTIAL','UKE','UNACCEPTED','INVALID')),
    score numeric CHECK (score >= 0 AND score <= 1000000000),
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (account_id,external_id)
);
CREATE INDEX luogu_observation_recent ON luogu_observation (account_id,id DESC);

CREATE FUNCTION clear_luogu_device() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME='member' THEN
        DELETE FROM luogu_device d USING oj_account a WHERE a.member_id=OLD.id AND a.id=d.account_id;
    ELSE
        DELETE FROM luogu_device WHERE account_id=OLD.id;
        DELETE FROM luogu_observation WHERE account_id=OLD.id;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER clear_device_member AFTER UPDATE OF archived_at,role,must_change_password,password_hash ON member
    FOR EACH ROW WHEN (NEW.archived_at IS NOT NULL OR NEW.role<>'member' OR NEW.must_change_password
        OR NEW.password_hash IS DISTINCT FROM OLD.password_hash)
    EXECUTE FUNCTION clear_luogu_device();

CREATE TRIGGER clear_device_account AFTER UPDATE OF verified_at,disabled_at,external_key,member_id,platform ON oj_account
    FOR EACH ROW WHEN (NEW.verified_at IS NULL OR NEW.disabled_at IS NOT NULL
        OR OLD.member_id<>NEW.member_id OR OLD.external_key<>NEW.external_key OR OLD.platform<>NEW.platform)
    EXECUTE FUNCTION clear_luogu_device();
