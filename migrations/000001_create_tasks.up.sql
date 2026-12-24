-- Requires MySQL 8.0.16 or newer so CHECK constraints are enforced.
-- Application connections must use UTC. Future repository operations explicitly write
-- created_at and updated_at in UTC; M0 defines this schema but does not connect to MySQL.
CREATE TABLE tasks (
    task_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    idempotency_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    task_type VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    payload LONGBLOB NOT NULL,
    payload_hash BINARY(32) NOT NULL,
    state VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    attempt BIGINT UNSIGNED NOT NULL DEFAULT 0,
    fencing_token BIGINT UNSIGNED NOT NULL DEFAULT 0,
    lease_owner VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL,
    lease_expires_at DATETIME(6) NULL,
    max_attempts BIGINT UNSIGNED NOT NULL,
    next_run_at DATETIME(6) NULL,
    result LONGBLOB NULL,
    last_error MEDIUMBLOB NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (task_id),
    UNIQUE KEY uq_tasks_idempotency_key (idempotency_key),
    KEY idx_tasks_state_next_run (state, next_run_at, task_id),
    KEY idx_tasks_state_lease_expiry (state, lease_expires_at, task_id),
    CONSTRAINT chk_tasks_state CHECK (state IN ('Pending', 'Running', 'RetryWaiting', 'Succeeded', 'Failed', 'Cancelled')),
    CONSTRAINT chk_tasks_max_attempts CHECK (max_attempts >= 1),
    CONSTRAINT chk_tasks_attempt_within_limit CHECK (attempt <= max_attempts)
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_bin;
