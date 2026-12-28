CREATE TABLE IF NOT EXISTS daily_reports (
    id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
    report_date DATE NOT NULL,
    edition VARCHAR(12) NOT NULL,
    cutoff BIGINT NOT NULL,
    claimed_at BIGINT NOT NULL,
    payload JSON NULL,
    UNIQUE KEY uq_daily_edition (report_date, edition),
    UNIQUE KEY uq_daily_cutoff (cutoff)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS report_subscriptions (
    user_id BIGINT NOT NULL PRIMARY KEY,
    morning BOOLEAN NOT NULL DEFAULT FALSE,
    evening BOOLEAN NOT NULL DEFAULT FALSE,
    in_app BOOLEAN NOT NULL DEFAULT TRUE,
    pushplus BOOLEAN NOT NULL DEFAULT FALSE,
    include_holdings BOOLEAN NOT NULL DEFAULT FALSE,
    push_amounts BOOLEAN NOT NULL DEFAULT FALSE,
    amount_token_hash BINARY(32) NULL,
    updated_at BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS report_deliveries (
    report_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    channel VARCHAR(12) NOT NULL,
    status VARCHAR(12) NOT NULL,
    attempts TINYINT UNSIGNED NOT NULL DEFAULT 0,
    last_attempt_at BIGINT NULL,
    personal JSON NULL,
    created_at BIGINT NOT NULL,
    read_at BIGINT NULL,
    PRIMARY KEY (report_id, user_id, channel),
    KEY idx_report_push (channel, status, last_attempt_at),
    KEY idx_report_inbox (user_id, channel, read_at, report_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
