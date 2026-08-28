-- 000025: keunikan formasi fleet yang selama ini hanya dijaga frontend.
-- 1. digger_code unik antar fleet_settings — dua admin (atau tab basi) yang
--    sama-sama membuat "EX5002" menghasilkan dua baris yang dipetakan FE ke
--    id UI yang sama ("fl-EX5002") dan merusak dialog edit.
-- 2. unit_code unik antar fleet_setting_units — satu unit satu fleet; tanpa
--    ini auto-alokasi mengiterasi unit yang sama di dua fleet dan
--    menugaskan dua operator ke satu unit fisik.
-- Dedupe dulu (pertahankan id terkecil; FK fleet_setting_units ber-CASCADE),
-- baru pasang indeksnya.

DELETE FROM fleet_settings
WHERE id NOT IN (
    SELECT MIN(id) FROM fleet_settings GROUP BY digger_code
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_fleet_settings_digger
    ON fleet_settings (digger_code);

DELETE FROM fleet_setting_units
WHERE (fleet_setting_id, unit_code) NOT IN (
    SELECT MIN(fleet_setting_id), unit_code
    FROM fleet_setting_units GROUP BY unit_code
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_fleet_setting_units_unit
    ON fleet_setting_units (unit_code);
