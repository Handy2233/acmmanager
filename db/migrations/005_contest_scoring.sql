-- A trustworthy platform maximum may exist for point-based contests.
-- Missing and zero are different: a missing maximum never implies zero points.
ALTER TABLE contest ADD COLUMN platform_full_score double precision
    CHECK (platform_full_score > 0 AND platform_full_score <= 1000000000);

-- A revision is retained even on resetting to defaults to prevent an older
-- form from replacing a coach's most recent decision. History lives in audit_event.
CREATE TABLE contest_scoring (
    contest_id bigint PRIMARY KEY REFERENCES contest,
    level smallint NOT NULL CHECK (level BETWEEN 0 AND 4),
    full_score double precision CHECK (full_score > 0 AND full_score <= 1000000000),
    excluded boolean NOT NULL DEFAULT false,
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 240),
    revision integer NOT NULL CHECK (revision > 0),
    changed_by bigint NOT NULL REFERENCES member,
    changed_at timestamptz NOT NULL DEFAULT now()
);
