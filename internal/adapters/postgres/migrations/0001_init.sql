CREATE TABLE webhook_deliveries (
    delivery_id text PRIMARY KEY,
    received_at timestamptz NOT NULL DEFAULT now()
);

CREATE SEQUENCE lease_token_seq;

CREATE TABLE branch_leases (
    branch     text PRIMARY KEY,
    holder     text NOT NULL,
    token      bigint NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE pending_merges (
    pr_id        bigint PRIMARY KEY,
    head_sha     text NOT NULL,
    lease_branch text NOT NULL,
    lease_holder text NOT NULL,
    lease_token  bigint NOT NULL,
    started_at   timestamptz NOT NULL
);

CREATE TABLE decision_log (
    id                 bigserial PRIMARY KEY,
    pr_id              bigint NOT NULL,
    head_sha           text NOT NULL,
    destination_branch text NOT NULL,
    policy_version     text NOT NULL,
    mode               text NOT NULL,
    state              text NOT NULL,
    action             text NOT NULL,
    result             text NOT NULL,
    detail             text NOT NULL,
    verdicts           jsonb NOT NULL,
    fingerprint        text NOT NULL,
    recorded_at        timestamptz NOT NULL
);

CREATE INDEX decision_log_pr_idx ON decision_log (pr_id, id DESC);

CREATE TABLE outbox (
    id            bigserial PRIMARY KEY,
    event_type    text NOT NULL,
    payload       jsonb NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    dispatched_at timestamptz
);

CREATE INDEX outbox_pending_idx ON outbox (id) WHERE dispatched_at IS NULL;

CREATE TABLE pr_comments (
    pr_id      bigint PRIMARY KEY,
    comment_id bigint NOT NULL,
    body_hash  text NOT NULL
);
