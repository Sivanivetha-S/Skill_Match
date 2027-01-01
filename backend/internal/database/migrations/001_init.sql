-- 001_init.sql: initial schema, matching docs/SYSTEM_DESIGN.md section 4.
-- user_id is NULL for guest data. Guest analyses carry a hashed token and an expiry.

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    email         TEXT NOT NULL UNIQUE COLLATE NOCASE
                  CHECK (length(email) BETWEEN 5 AND 254),
    password_hash TEXT NOT NULL,
    full_name     TEXT NOT NULL CHECK (length(full_name) BETWEEN 1 AND 100),
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS resumes (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id           INTEGER REFERENCES users(id) ON DELETE CASCADE,
    original_filename TEXT NOT NULL CHECK (length(original_filename) <= 255),
    extracted_text    TEXT NOT NULL CHECK (length(extracted_text) BETWEEN 100 AND 60000),
    char_count        INTEGER NOT NULL,
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS job_descriptions (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id          INTEGER REFERENCES users(id) ON DELETE CASCADE,
    title            TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 150),
    company          TEXT CHECK (company IS NULL OR length(company) <= 150),
    description_text TEXT NOT NULL CHECK (length(description_text) BETWEEN 100 AND 20000),
    created_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS analyses (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    public_id            TEXT NOT NULL UNIQUE,
    user_id              INTEGER REFERENCES users(id) ON DELETE CASCADE,
    guest_token_hash     TEXT,
    resume_id            INTEGER NOT NULL REFERENCES resumes(id) ON DELETE CASCADE,
    job_description_id   INTEGER NOT NULL REFERENCES job_descriptions(id) ON DELETE CASCADE,
    status               TEXT NOT NULL DEFAULT 'pending'
                         CHECK (status IN ('pending','completed','failed')),
    match_score          REAL CHECK (match_score IS NULL OR match_score BETWEEN 0 AND 100),
    score_breakdown_json TEXT,
    summary              TEXT,
    error_message        TEXT,
    expires_at           DATETIME,
    created_at           DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    -- exactly one owner type: a registered user OR a guest token
    CHECK (
        (user_id IS NOT NULL AND guest_token_hash IS NULL AND expires_at IS NULL) OR
        (user_id IS NULL AND guest_token_hash IS NOT NULL AND expires_at IS NOT NULL)
    )
);

CREATE TABLE IF NOT EXISTS skill_results (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    analysis_id       INTEGER NOT NULL REFERENCES analyses(id) ON DELETE CASCADE,
    skill_name        TEXT NOT NULL,
    category          TEXT NOT NULL
                      CHECK (category IN ('technical','tool','soft','domain','other')),
    importance        TEXT NOT NULL CHECK (importance IN ('required','preferred')),
    status            TEXT NOT NULL
                      CHECK (status IN ('MATCHED','PARTIAL','NOT_DEMONSTRATED')),
    evidence          TEXT,
    evidence_verified INTEGER NOT NULL DEFAULT 0 CHECK (evidence_verified IN (0,1)),
    explanation       TEXT NOT NULL,
    recommendation    TEXT,
    weight            REAL NOT NULL CHECK (weight > 0),
    match_value       REAL NOT NULL CHECK (match_value IN (0.0, 0.5, 1.0))
);

CREATE TABLE IF NOT EXISTS roadmaps (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    analysis_id  INTEGER NOT NULL UNIQUE REFERENCES analyses(id) ON DELETE CASCADE,
    roadmap_json TEXT NOT NULL,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_resumes_user       ON resumes(user_id);
CREATE INDEX IF NOT EXISTS idx_jobs_user          ON job_descriptions(user_id);
CREATE INDEX IF NOT EXISTS idx_analyses_user_date ON analyses(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_analyses_expires   ON analyses(expires_at) WHERE expires_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_skill_results_an   ON skill_results(analysis_id);
