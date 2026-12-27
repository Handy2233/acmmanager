-- Authorization is per verified external account. A new consent always gets
-- a fresh number, so the old session file cannot be picked up on re-enrolment.
CREATE TABLE collector_grant (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES oj_account,
    authorized_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_at timestamptz,
    checked_at timestamptz,
    succeeded_at timestamptz,
    status text NOT NULL DEFAULT 'ready'
        CHECK (status IN ('ready','ok','limited','expired','mismatch','error'))
);
CREATE UNIQUE INDEX collector_active ON collector_grant(account_id) WHERE revoked_at IS NULL;

-- Make revocation part of the same transaction as the identity change.
CREATE FUNCTION revoke_collector_access() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'member' THEN
        UPDATE collector_grant g SET revoked_at=clock_timestamp()
        FROM oj_account a WHERE a.id=g.account_id AND a.member_id=NEW.id AND g.revoked_at IS NULL;
    ELSE
        UPDATE collector_grant SET revoked_at=clock_timestamp()
        WHERE account_id=NEW.id AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER revoke_collector_leader AFTER UPDATE OF is_leader,archived_at,must_change_password,role ON member
    FOR EACH ROW WHEN (OLD.is_leader AND
      (NOT NEW.is_leader OR NEW.archived_at IS NOT NULL OR NEW.must_change_password OR NEW.role<>'member'))
    EXECUTE FUNCTION revoke_collector_access();
CREATE TRIGGER revoke_collector_account AFTER UPDATE OF disabled_at,verified_at,external_key,platform,member_id ON oj_account
    FOR EACH ROW WHEN (NEW.disabled_at IS NOT NULL OR NEW.verified_at IS NULL
        OR OLD.external_key<>NEW.external_key OR OLD.platform<>NEW.platform OR OLD.member_id<>NEW.member_id)
    EXECUTE FUNCTION revoke_collector_access();

-- No raw session, UID, individual results or upstream responses belong in
-- the diagnostic history. The two clocks have deliberately different meanings.
CREATE TABLE collector_run (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    contest_id bigint NOT NULL REFERENCES contest,
    started_at timestamptz NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz,
    total integer NOT NULL CHECK(total>0),
    success integer NOT NULL CHECK(success>=0 AND success<=total),
    conflicts integer NOT NULL CHECK(conflicts>=0),
    duplicates integer NOT NULL CHECK(duplicates>=0),
    method text NOT NULL CHECK(method IN ('single','latest','consensus','unanimous','complementary','conflict','none')),
    status text NOT NULL CHECK(status IN ('success','partial','conflict','failed','stale'))
);
CREATE INDEX collector_run_event ON collector_run(contest_id,started_at DESC);
CREATE INDEX collector_run_recent ON collector_run(observed_at DESC,id DESC);
