-- 011_device_tags.sql — indexed tag membership for large device fleets.
--
-- devices.tags remains the API source of truth (JSON array). device_tags is a
-- denormalized index maintained on create/update so account+tag lookups avoid
-- scanning every device with json_each / LIKE.

CREATE TABLE device_tags (
    device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    account_id INTEGER NOT NULL,
    tag TEXT NOT NULL,
    PRIMARY KEY (device_id, tag)
);
CREATE INDEX idx_device_tags_account_tag ON device_tags(account_id, tag, device_id);

-- Backfill from existing JSON tags.
-- sqlite:begin
INSERT OR IGNORE INTO device_tags(device_id, account_id, tag)
SELECT d.id, pr.account_id, trim(je.value)
FROM devices d
JOIN products pr ON pr.id = d.product_pk
JOIN json_each(d.tags) AS je
WHERE typeof(je.value) = 'text' AND length(trim(je.value)) > 0;
-- sqlite:end
-- pg:begin
INSERT INTO device_tags(device_id, account_id, tag)
SELECT d.id, pr.account_id, trim(je.value)
FROM devices d
JOIN products pr ON pr.id = d.product_pk
CROSS JOIN LATERAL jsonb_array_elements_text(d.tags::jsonb) AS je(value)
WHERE length(trim(je.value)) > 0
ON CONFLICT DO NOTHING;
-- pg:end
