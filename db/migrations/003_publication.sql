-- Only the report subject and coaches can read a personal snapshot.
-- Legacy snapshots without an explicit subject remain coach-only.
ALTER TABLE report_snapshot
    ADD COLUMN member_id bigint REFERENCES member,
    ADD COLUMN selection_id bigint REFERENCES selection,
    ADD COLUMN starts_on date,
    ADD COLUMN until_on date,
    ADD COLUMN note text NOT NULL DEFAULT '';
ALTER TABLE report_snapshot ADD CONSTRAINT snapshot_target
    CHECK ((purpose='selection' AND selection_id IS NOT NULL AND member_id IS NULL
            AND starts_on IS NULL AND until_on IS NULL)
        OR (purpose IN ('growth','assessment') AND member_id IS NOT NULL
            AND selection_id IS NULL AND starts_on IS NOT NULL AND until_on IS NOT NULL AND starts_on < until_on)) NOT VALID;
CREATE INDEX snapshot_subject ON report_snapshot(member_id,as_of DESC);
CREATE INDEX appeal_coverage ON appeal(kind,object_id,member_id) WHERE resolved_at IS NULL;
