-- Asymmetric verification (v2):
--   Seekers  = phone + email (light, keeps anonymity).
--   Listeners = selfie/liveness video + a social handle, admin-reviewed (strong).

-- Seeker email (the light gate). email_verified flips after the code check.
ALTER TABLE accounts ADD COLUMN email TEXT;
ALTER TABLE accounts ADD COLUMN email_verified BOOLEAN NOT NULL DEFAULT false;

-- Listener verification gets a genuineness signal alongside the (video) selfie.
-- The video itself reuses verifications.doc_ref with doc_type='video_selfie'.
ALTER TABLE verifications ADD COLUMN social_handle TEXT;
