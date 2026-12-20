-- +goose Up
CREATE TABLE accounts (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL
);

CREATE TABLE account_identities (
    id uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts(id),
    provider text NOT NULL CHECK (provider IN ('email', 'google')),
    subject text NOT NULL CHECK (subject <> ''),
    display_email text,
    created_at timestamptz NOT NULL,
    UNIQUE (provider, subject),
    UNIQUE (account_id, provider)
);
CREATE INDEX identities_verified_email ON account_identities (display_email);

CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    account_id uuid REFERENCES accounts(id),
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at timestamptz CHECK (revoked_at >= created_at)
);

-- Keep the newest challenge for the whole browser/purpose/session flow.
-- A sign-in flow can carry a proven guest session; a link requires an account.
CREATE TABLE email_code_challenges (
    id uuid PRIMARY KEY,
    email text NOT NULL CHECK (email <> '' AND email = lower(btrim(email))),
    code_digest bytea NOT NULL CHECK (octet_length(code_digest) = 32),
    browser_binding_digest bytea NOT NULL CHECK (octet_length(browser_binding_digest) = 32),
    intent text NOT NULL CHECK (intent IN ('sign_in', 'link_email')),
    session_id uuid REFERENCES sessions(id),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at = created_at + interval '10 minutes'),
    used_at timestamptz CHECK (used_at >= created_at),
    failed_attempts integer NOT NULL DEFAULT 0 CHECK (failed_attempts BETWEEN 0 AND 5),
    CHECK (intent <> 'link_email' OR session_id IS NOT NULL),
    UNIQUE NULLS NOT DISTINCT (browser_binding_digest, intent, session_id)
);

-- Deliberately no challenge FK: replacement/consumption cannot refund a budget.
CREATE TABLE email_code_issuances (
    challenge_id uuid PRIMARY KEY,
    email text NOT NULL,
    issued_at timestamptz NOT NULL
);
CREATE INDEX email_issuance_budget ON email_code_issuances (email, issued_at);

CREATE TABLE question_bank_versions (
    id uuid PRIMARY KEY,
    approved_on date NOT NULL UNIQUE,
    source_url text NOT NULL,
    imported_at timestamptz NOT NULL,
    is_active boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX one_active_bank ON question_bank_versions (is_active) WHERE is_active;

CREATE TABLE question_topics (
    id uuid PRIMARY KEY,
    bank_version_id uuid NOT NULL REFERENCES question_bank_versions(id),
    topic_number integer NOT NULL CHECK (topic_number > 0),
    subtopic_number integer CHECK (subtopic_number > 0),
    title text NOT NULL,
    UNIQUE NULLS NOT DISTINCT (bank_version_id, topic_number, subtopic_number)
);
CREATE TABLE questions (
    id uuid PRIMARY KEY,
    topic_id uuid NOT NULL REFERENCES question_topics(id),
    position integer NOT NULL CHECK (position > 0),
    prompt text NOT NULL CHECK (prompt <> ''),
    UNIQUE (topic_id, position)
);
CREATE TABLE question_answer_options (
    question_id uuid NOT NULL REFERENCES questions(id),
    position integer NOT NULL CHECK (position BETWEEN 1 AND 5),
    body text NOT NULL CHECK (body <> ''),
    PRIMARY KEY (question_id, position)
);
CREATE TABLE question_solutions (
    question_id uuid PRIMARY KEY REFERENCES questions(id),
    correct_answer_position integer NOT NULL,
    FOREIGN KEY (question_id, correct_answer_position) REFERENCES question_answer_options(question_id, position)
);
CREATE TABLE question_images (
    id uuid PRIMARY KEY,
    question_id uuid NOT NULL REFERENCES questions(id),
    position integer NOT NULL CHECK (position > 0),
    storage_key text NOT NULL CHECK (storage_key <> ''),
    content_type text NOT NULL,
    content_digest bytea NOT NULL CHECK (octet_length(content_digest) = 32),
    alt_text text,
    UNIQUE (question_id, position)
);

-- +goose StatementBegin
CREATE FUNCTION check_question_choices() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target uuid; choices integer; first_position integer; last_position integer;
BEGIN
    IF TG_TABLE_NAME = 'questions' THEN target := NEW.id;
    ELSIF TG_OP = 'DELETE' THEN target := OLD.question_id;
    ELSE target := NEW.question_id;
    END IF;
    IF NOT EXISTS (SELECT FROM questions WHERE id=target) THEN RETURN NULL; END IF;
    SELECT count(*), min(position), max(position) INTO choices,first_position,last_position
        FROM question_answer_options WHERE question_id=target;
    IF choices NOT BETWEEN 2 AND 5 OR first_position<>1 OR last_position<>choices OR
       NOT EXISTS (SELECT FROM question_solutions WHERE question_id=target) THEN
        RAISE EXCEPTION 'question requires consecutive choices and one solution' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER complete_question AFTER INSERT OR UPDATE ON questions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_question_choices();
CREATE CONSTRAINT TRIGGER complete_choices AFTER INSERT OR UPDATE OR DELETE ON question_answer_options DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_question_choices();
CREATE CONSTRAINT TRIGGER complete_solution AFTER INSERT OR UPDATE OR DELETE ON question_solutions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_question_choices();

CREATE TABLE exams (
    id uuid PRIMARY KEY,
    account_id uuid REFERENCES accounts(id),
    guest_session_id uuid REFERENCES sessions(id),
    bank_version_id uuid NOT NULL REFERENCES question_bank_versions(id),
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    score integer CHECK (score BETWEEN 0 AND 20),
    abandoned boolean NOT NULL DEFAULT false,
    CHECK (num_nonnulls(account_id, guest_session_id) = 1),
    CHECK ((ended_at IS NULL AND score IS NULL AND NOT abandoned) OR
           (ended_at IS NOT NULL AND score IS NOT NULL AND ended_at >= started_at AND ended_at <= started_at + interval '20 minutes'))
);
CREATE UNIQUE INDEX one_active_account_exam ON exams (account_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX one_active_guest_exam ON exams (guest_session_id) WHERE ended_at IS NULL;
CREATE INDEX due_exams ON exams (started_at, id) WHERE ended_at IS NULL;
CREATE INDEX account_results ON exams (account_id, ended_at DESC, id DESC) WHERE ended_at IS NOT NULL;
CREATE INDEX guest_results ON exams (guest_session_id, ended_at DESC, id DESC) WHERE ended_at IS NOT NULL;

CREATE TABLE question_answer_attempts (
    id uuid PRIMARY KEY,
    question_id uuid NOT NULL REFERENCES questions(id),
    exam_id uuid REFERENCES exams(id),
    exam_position integer CHECK (exam_position BETWEEN 1 AND 20),
    answer_position integer,
    unsure boolean,
    submitted_at timestamptz,
    CHECK ((exam_id IS NULL) = (exam_position IS NULL)),
    CHECK (num_nonnulls(answer_position, unsure, submitted_at) IN (0, 3)),
    CHECK (exam_id IS NOT NULL OR submitted_at IS NOT NULL),
    UNIQUE (exam_id, exam_position),
    UNIQUE (exam_id, question_id),
    FOREIGN KEY (question_id, answer_position) REFERENCES question_answer_options(question_id, position)
);
CREATE INDEX submitted_question_answers ON question_answer_attempts (question_id, submitted_at DESC, id DESC) WHERE submitted_at IS NOT NULL;
CREATE TABLE learn_items (
    attempt_id uuid PRIMARY KEY REFERENCES question_answer_attempts(id),
    account_id uuid NOT NULL REFERENCES accounts(id)
);
CREATE INDEX account_learn_items ON learn_items (account_id, attempt_id);

-- +goose StatementBegin
CREATE FUNCTION check_guest_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.guest_session_id IS NOT NULL AND EXISTS (
        SELECT FROM sessions WHERE id = NEW.guest_session_id AND account_id IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'exam guest owner must be a guest session' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER exam_guest_owner BEFORE INSERT OR UPDATE ON exams FOR EACH ROW EXECUTE FUNCTION check_guest_owner();

-- +goose StatementBegin
CREATE FUNCTION keep_session_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.account_id IS DISTINCT FROM OLD.account_id THEN
        RAISE EXCEPTION 'session ownership is immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER session_owner BEFORE UPDATE ON sessions FOR EACH ROW EXECUTE FUNCTION keep_session_owner();

-- +goose StatementBegin
CREATE FUNCTION check_attempt() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE pinned_bank uuid; question_bank uuid;
BEGIN
    IF TG_OP = 'UPDATE' AND (NEW.id, NEW.question_id, NEW.exam_id, NEW.exam_position) IS DISTINCT FROM
                           (OLD.id, OLD.question_id, OLD.exam_id, OLD.exam_position) THEN
        RAISE EXCEPTION 'attempt identity and ticket are immutable' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.submitted_at IS NOT NULL AND
       (NEW.answer_position, NEW.unsure, NEW.submitted_at) IS DISTINCT FROM
       (OLD.answer_position, OLD.unsure, OLD.submitted_at) THEN
        RAISE EXCEPTION 'submitted answer is immutable' USING ERRCODE = '23514';
    END IF;
    IF NEW.exam_id IS NOT NULL THEN
        SELECT bank_version_id INTO pinned_bank FROM exams WHERE id = NEW.exam_id;
        SELECT t.bank_version_id INTO question_bank FROM questions q JOIN question_topics t ON t.id=q.topic_id WHERE q.id=NEW.question_id;
        IF pinned_bank IS DISTINCT FROM question_bank THEN
            RAISE EXCEPTION 'exam slot is outside pinned bank' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER valid_attempt BEFORE INSERT OR UPDATE ON question_answer_attempts FOR EACH ROW EXECUTE FUNCTION check_attempt();

-- A transaction must publish a full ticket and exactly one ownership link for
-- practice. Deferred checks allow inserting related rows in one transaction.
-- +goose StatementBegin
CREATE FUNCTION check_exam_ticket() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target uuid;
BEGIN
    IF TG_TABLE_NAME = 'exams' THEN target := NEW.id;
    ELSIF TG_OP = 'DELETE' THEN target := OLD.exam_id;
    ELSE target := NEW.exam_id;
    END IF;
    IF target IS NOT NULL AND EXISTS (SELECT FROM exams WHERE id=target) AND
       (SELECT count(*) FROM question_answer_attempts WHERE exam_id=target) <> 20 THEN
        RAISE EXCEPTION 'exam requires exactly 20 slots' USING ERRCODE = '23514';
    END IF;
    IF target IS NOT NULL AND EXISTS (
        SELECT FROM question_answer_attempts a JOIN exams e ON e.id=a.exam_id
        JOIN questions q ON q.id=a.question_id JOIN question_topics t ON t.id=q.topic_id
        WHERE e.id=target AND t.bank_version_id<>e.bank_version_id
    ) THEN
        RAISE EXCEPTION 'exam ticket must stay in its pinned bank' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER complete_exam_ticket AFTER INSERT OR UPDATE ON exams DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_exam_ticket();
CREATE CONSTRAINT TRIGGER complete_exam_slots AFTER INSERT OR UPDATE OR DELETE ON question_answer_attempts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_exam_ticket();

-- +goose StatementBegin
CREATE FUNCTION check_practice_link() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target uuid; exam uuid; link_count integer;
BEGIN
    IF TG_TABLE_NAME = 'learn_items' THEN
        IF TG_OP = 'DELETE' THEN target := OLD.attempt_id; ELSE target := NEW.attempt_id; END IF;
    ELSE target := NEW.id;
    END IF;
    SELECT exam_id INTO exam FROM question_answer_attempts WHERE id=target;
    IF NOT FOUND THEN RETURN NULL; END IF;
    SELECT count(*) INTO link_count FROM learn_items WHERE attempt_id=target;
    IF (exam IS NULL AND link_count <> 1) OR (exam IS NOT NULL AND link_count <> 0) THEN
        RAISE EXCEPTION 'practice ownership requires a submitted non-exam attempt' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER practice_attempt_owner AFTER INSERT OR UPDATE ON question_answer_attempts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_practice_link();
CREATE CONSTRAINT TRIGGER practice_link_owner AFTER INSERT OR UPDATE OR DELETE ON learn_items DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_practice_link();

-- +goose StatementBegin
CREATE FUNCTION keep_practice_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.attempt_id, NEW.account_id) IS DISTINCT FROM (OLD.attempt_id, OLD.account_id) THEN
        RAISE EXCEPTION 'practice ownership is immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER practice_owner BEFORE UPDATE ON learn_items FOR EACH ROW EXECUTE FUNCTION keep_practice_owner();
