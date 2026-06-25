ALTER TABLE profiles
    DROP COLUMN IF EXISTS gender,
    DROP COLUMN IF EXISTS onboarded;

DROP TYPE IF EXISTS gender_type;
