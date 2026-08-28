-- Baris kembar yang dihapus migrasi up TIDAK dapat dikembalikan; down ini
-- hanya melepas constraint dan kolom tambahannya.
DROP TABLE IF EXISTS ftw_sync_runs;
DROP TABLE IF EXISTS ftw_sync_state;
DROP INDEX IF EXISTS uq_ftw_logs_nik_date_shift;
ALTER TABLE ftw_logs DROP COLUMN IF EXISTS source_summary_id;
ALTER TABLE ftw_logs DROP CONSTRAINT IF EXISTS ftw_logs_source_check;
ALTER TABLE ftw_logs DROP COLUMN IF EXISTS source;
ALTER TABLE ftw_logs ALTER COLUMN shift DROP NOT NULL;
