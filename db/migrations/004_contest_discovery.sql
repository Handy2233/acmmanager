-- A feed tracks schedule refreshes independently of account-level sync.
CREATE TABLE contest_feed (
    platform text PRIMARY KEY REFERENCES oj_platform,
    checked_at timestamptz,
    synced_at timestamptz,
    event_count integer NOT NULL DEFAULT 0 CHECK (event_count >= 0),
    last_error text NOT NULL DEFAULT '',
    requested_at timestamptz,
    lease_until timestamptz
);

-- Absence of this row means a manually managed event. The cache holds only
-- matched team entries. It does not publish scores or imply attendance.
CREATE TABLE contest_automation (
    contest_id bigint PRIMARY KEY REFERENCES contest,
    series text NOT NULL CHECK (btrim(series)<>''),
    attempted_at timestamptz,
    fetched_at timestamptz,
    matched integer NOT NULL DEFAULT 0 CHECK (matched >= 0),
    limited boolean NOT NULL DEFAULT false,
    notice text NOT NULL DEFAULT '',
    last_error text NOT NULL DEFAULT '',
    board jsonb
);
CREATE INDEX contest_source_key ON contest(platform, external_key)
    WHERE format='solo' AND kind<>'virtual' AND external_key IS NOT NULL;
CREATE INDEX contest_pending_end ON contest(platform, ends_at DESC)
    WHERE phase IN ('scheduled','provisional');
