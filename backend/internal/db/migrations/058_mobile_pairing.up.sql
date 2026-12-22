-- Mobile app pairing: short-lived, single-use codes shown as a QR code in
-- Settings > Mobile App. Redeeming one mints an API key for the user; the row then
-- links to that key, so deleting the key (revoking the device) removes it too.
CREATE TABLE IF NOT EXISTS mobile_pairing_codes (
  id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id      UUID        NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash   TEXT        NOT NULL UNIQUE,
  expires_at  TIMESTAMPTZ NOT NULL,
  used_at     TIMESTAMPTZ,
  device_name TEXT,
  api_key_id  UUID        REFERENCES api_keys(id) ON DELETE CASCADE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_mobile_pairing_codes_user_id    ON mobile_pairing_codes (user_id);
CREATE INDEX IF NOT EXISTS idx_mobile_pairing_codes_api_key_id ON mobile_pairing_codes (api_key_id);
