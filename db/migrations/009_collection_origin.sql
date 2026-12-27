-- Preserve unknown provenance for receipts created before source tracking.
ALTER TABLE collector_run
    ADD COLUMN origin text NOT NULL DEFAULT 'unknown' CHECK (origin IN ('unknown','leader','standard')),
    DROP CONSTRAINT collector_run_status_check,
    ADD CONSTRAINT collector_run_status_check
        CHECK (status IN ('success','partial','conflict','failed','stale','reduced'));
