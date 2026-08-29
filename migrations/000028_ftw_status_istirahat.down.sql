-- Kembalikan kosakata lama: band kurang tidur bernama 'spare' + CHECK lama.
ALTER TABLE ftw_logs DROP CONSTRAINT IF EXISTS ftw_logs_status_check;

UPDATE ftw_logs SET status = 'spare' WHERE status = 'istirahat';

ALTER TABLE ftw_logs
    ADD CONSTRAINT ftw_logs_status_check
    CHECK (status IN ('fit', 'spare', 'pulang', 'belum'));
