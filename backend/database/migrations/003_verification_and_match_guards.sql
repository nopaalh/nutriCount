-- Close FV-09 (expired verification code consumption) and FV-10 (approved 2-way borrowing cycles).
-- Longer borrowing cycles (length >= 3) must still be prevented by the matching/borrowing service.

ALTER TABLE email_verification_code
    ADD CONSTRAINT verification_code_consumed_before_expiry
        CHECK (consumed_at IS NULL OR consumed_at <= expires_at);

CREATE UNIQUE INDEX food_match_no_approved_two_cycle
    ON food_match (
        LEAST(target_composition_id, donor_composition_id),
        GREATEST(target_composition_id, donor_composition_id)
    )
    WHERE status = 'APPROVED';
