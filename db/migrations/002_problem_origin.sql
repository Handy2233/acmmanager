-- Keep the platform-specific task reference even when two OJs share a
-- canonical problem. A member's proposed problem title stays on their log.
ALTER TABLE training_log
    ADD COLUMN claimed_name text NOT NULL DEFAULT '',
    ADD COLUMN platform text,
    ADD COLUMN problem_key text,
    ADD FOREIGN KEY (platform,problem_key) REFERENCES problem_ref(platform,external_key) MATCH FULL;
ALTER TABLE task
    ADD COLUMN platform text,
    ADD COLUMN problem_key text,
    ADD FOREIGN KEY (platform,problem_key) REFERENCES problem_ref(platform,external_key) MATCH FULL;
