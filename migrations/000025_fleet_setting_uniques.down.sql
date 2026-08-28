-- 000025 down: lepas indeks unik formasi fleet (baris hasil dedupe tidak
-- bisa dipulihkan).
DROP INDEX IF EXISTS uq_fleet_setting_units_unit;
DROP INDEX IF EXISTS uq_fleet_settings_digger;
