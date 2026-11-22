BEGIN;

DO $$
DECLARE
    test_user_id UUID;
    code_id UUID;
    tkpi_id UUID;
    rel_id UUID;
    food_a UUID;
    food_b UUID;
    comp_a UUID;
    comp_b UUID;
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

    -- 2. FV-10: food_match no APPROVED 2-way cycle (A -> B and B -> A)
    SELECT id INTO tkpi_id FROM data_source WHERE code = 'TKPI';
    IF tkpi_id IS NULL THEN
        INSERT INTO data_source (code, name, priority_rank)
        VALUES ('TKPI_FV10', 'Synthetic TKPI', 99)
        RETURNING id INTO tkpi_id;
    END IF;

    INSERT INTO dataset_release (
        data_source_id, version_label, basis_amount, basis_unit, basis_description, is_active
    )
    VALUES (tkpi_id, 'fv10-synthetic-rel', 100, 'g', 'per 100 g', false)
    RETURNING id INTO rel_id;

    INSERT INTO food (food_name) VALUES ('FV10 Food A') RETURNING id INTO food_a;
    INSERT INTO food (food_name) VALUES ('FV10 Food B') RETURNING id INTO food_b;

    INSERT INTO food_composition (food_id, dataset_release_id, source_food_code, source_food_name, original_record)
    VALUES (food_a, rel_id, 'FV10_A', 'FV10 Food A', '{}'::jsonb)
    RETURNING id INTO comp_a;

    INSERT INTO food_composition (food_id, dataset_release_id, source_food_code, source_food_name, original_record)
    VALUES (food_b, rel_id, 'FV10_B', 'FV10 Food B', '{}'::jsonb)
    RETURNING id INTO comp_b;

    -- Insert APPROVED A -> B
    INSERT INTO food_match (target_composition_id, donor_composition_id, status, matching_method)
    VALUES (comp_a, comp_b, 'APPROVED', 'manual');

    -- Opposite APPROVED B -> A must be rejected (2-way cycle)
    BEGIN
        INSERT INTO food_match (target_composition_id, donor_composition_id, status, matching_method)
        VALUES (comp_b, comp_a, 'APPROVED', 'manual');
        RAISE EXCEPTION 'FAIL: approved 2-way food_match cycle accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;

    -- Opposite CANDIDATE or REJECTED B -> A is still allowed (not an approved cycle)
    INSERT INTO food_match (target_composition_id, donor_composition_id, status, matching_method)
    VALUES (comp_b, comp_a, 'CANDIDATE', 'manual');

    -- Promoting B -> A to APPROVED while A -> B is APPROVED must also be rejected
    BEGIN
        UPDATE food_match
        SET status = 'APPROVED'
        WHERE target_composition_id = comp_b AND donor_composition_id = comp_a;
        RAISE EXCEPTION 'FAIL: promoting opposite match to APPROVED accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;

    -- If A -> B is REJECTED, then B -> A can cleanly be APPROVED
    UPDATE food_match
    SET status = 'REJECTED'
    WHERE target_composition_id = comp_a AND donor_composition_id = comp_b;

    UPDATE food_match
    SET status = 'APPROVED'
    WHERE target_composition_id = comp_b AND donor_composition_id = comp_a;

    RAISE NOTICE 'PASS: all checks in 003_verification_and_match_guards.sql';
END;
$$;

ROLLBACK;
