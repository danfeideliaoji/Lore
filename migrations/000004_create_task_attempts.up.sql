CREATE TABLE task_attempts (
    audit_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    task_id CHAR(26) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    event_type VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    state VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    attempt BIGINT UNSIGNED NOT NULL,
    fencing_token BIGINT UNSIGNED NOT NULL,
    occurred_at DATETIME(6) NOT NULL,
    PRIMARY KEY (audit_id),
    KEY idx_task_attempts_task_audit (task_id, audit_id),
    CONSTRAINT chk_task_attempts_event_type CHECK (event_type IN ('Submitted', 'Acquired', 'Renewed', 'Succeeded', 'RetryWaiting', 'Failed', 'Cancelled', 'LeaseExpired')),
    CONSTRAINT chk_task_attempts_state CHECK (state IN ('Pending', 'Running', 'RetryWaiting', 'Succeeded', 'Failed', 'Cancelled'))
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_bin;
