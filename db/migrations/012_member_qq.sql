-- A self-declared avatar source, separate from verified OJ identities.
-- refresh_id reserves a write while the image is fetched without DB locks.
CREATE TABLE member_qq (
    member_id bigint PRIMARY KEY REFERENCES member ON DELETE CASCADE,
    refresh_id uuid NOT NULL DEFAULT gen_random_uuid(),
    qq text CHECK (qq ~ '^[1-9][0-9]{4,10}$'),
    avatar_png bytea,
    avatar_version uuid,
    CHECK ((avatar_png IS NULL) = (avatar_version IS NULL)),
    CHECK (avatar_png IS NULL OR (qq IS NOT NULL AND octet_length(avatar_png) BETWEEN 1 AND 524288))
);
