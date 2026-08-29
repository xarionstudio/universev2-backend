-- Revisi istilah FTW (29 Agu 2026):
-- band kurang tidur (4j00-5j29, dulu berstatus 'spare') kini 'istirahat'
-- (label UI: Diistirahatkan). 'spare' berubah makna menjadi status TURUNAN
-- saat baca — fit + punya data absen — dan TIDAK pernah disimpan lagi,
-- jadi seluruh baris 'spare' lama adalah band kurang tidur.
--
-- Urutan wajib DROP -> UPDATE -> ADD: CHECK bawaan init schema menolak
-- 'istirahat', dan ADD CONSTRAINT memvalidasi baris lama sehingga UPDATE
-- harus selesai dulu. 'spare' sengaja keluar dari daftar — tidak ada jalur
-- tulis yang menyimpannya lagi, dan constraint ini yang menegakkannya.
ALTER TABLE ftw_logs DROP CONSTRAINT IF EXISTS ftw_logs_status_check;

UPDATE ftw_logs SET status = 'istirahat' WHERE status = 'spare';

ALTER TABLE ftw_logs
    ADD CONSTRAINT ftw_logs_status_check
    CHECK (status IN ('fit', 'istirahat', 'pulang', 'belum'));
