-- Baris kembar yang dihapus oleh migrasi up TIDAK dapat dikembalikan;
-- down ini hanya melepas constraint-nya.
DROP INDEX IF EXISTS uq_attendance_logs_nik_date;
