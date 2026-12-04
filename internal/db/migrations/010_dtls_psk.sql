-- 010_dtls_psk.sql — separate DTLS-PSK key per device (embed firmware).
--
-- Devices created with dtls_psk=true, and rotated afterwards, store a 32-byte
-- random key here as 64 hex characters. The CoAP DTLS listener prefers it over
-- the legacy key (SHA-256 of the access token) that STM32 firmware derives on
-- the device. NULL keeps the legacy behaviour.

ALTER TABLE devices ADD COLUMN dtls_psk TEXT;