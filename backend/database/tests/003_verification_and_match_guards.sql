BEGIN;

DO $$
DECLARE
    test_user_id UUID;
    code_id UUID;
BEGIN
    -- 1. FV-09: email_verification_code consumed_at <= expires_at
    INSERT INTO app_user (username, email, password_hash)
    VALUES ('fv09_user', 'fv09@example.com', 'synthetic-password-hash')
    RETURNING id INTO test_user_id;

    INSERT INTO email_verification_code (user_id, code_hash)
    VALUES (test_user_id, decode(repeat('11', 32), 'hex'))
    RETURNING id INTO code_id;

    -- Consuming AFTER expires_at must be rejected
    BEGIN
        UPDATE email_verification_code
        SET consumed_at = expires_at + interval '1 second'
        WHERE id = code_id;
        RAISE EXCEPTION 'FAIL: expired verification code consumption accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;

    -- Consuming AT or BEFORE expires_at must succeed
    UPDATE email_verification_code
    SET consumed_at = expires_at
    WHERE id = code_id;

    RAISE NOTICE 'PASS: all checks in 003_verification_and_match_guards.sql';
END;
$$;

ROLLBACK;
