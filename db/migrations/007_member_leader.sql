-- Training leadership is an additional responsibility of an active student.
-- The original role and member_id continue to own all training history.
ALTER TABLE member ADD COLUMN is_leader boolean NOT NULL DEFAULT false;
ALTER TABLE member ADD CONSTRAINT active_member_leader
    CHECK (NOT is_leader OR (role='member' AND archived_at IS NULL));
