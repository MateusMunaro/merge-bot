CREATE TABLE merge_failures (
    pr_id     bigint PRIMARY KEY,
    head_sha  text NOT NULL,
    reason    text NOT NULL,
    failed_at timestamptz NOT NULL
);
