-- Close FV-09 (expired verification code consumption).

ALTER TABLE email_verification_code
    ADD CONSTRAINT verification_code_consumed_before_expiry
        CHECK (consumed_at IS NULL OR consumed_at <= expires_at);
