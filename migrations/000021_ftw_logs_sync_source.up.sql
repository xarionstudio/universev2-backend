-- Menyiapkan ftw_logs untuk ditulis oleh DUA sumber sekaligus: input manual
-- (POST /api/ftw/submit) dan penarikan terjadwal dari database wearable
-- (tabel public.summaries di server lain, satu jaringan).
--
-- Tanpa kunci unik, worker yang berjalan tiap 10 menit akan menyisipkan ulang
-- baris yang sama pada SETIAP tick: dalam satu window 4 jam itu 24 salinan per
-- karyawan. Duplikatnya bukan sekadar sampah — dashboard_service menghitung
-- tiap baris apa adanya (summary.FTW.Total++), jadi angkanya langsung salah.

-- 1. shift ikut jadi bagian kunci, tapi baris lama boleh NULL (kolomnya tidak
--    pernah NOT NULL sejak 000001). Isi dulu dari send_time bila ada —
--    'HH:MM' zero-padded aman dibandingkan sebagai teks — sisanya 'pagi'.
UPDATE ftw_logs
SET shift = CASE
        WHEN send_time IS NOT NULL
         AND send_time <> ''
         AND left(send_time, 5) >= '12:00' THEN 'malam'
        ELSE 'pagi'
    END
WHERE shift IS NULL;

ALTER TABLE ftw_logs ALTER COLUMN shift SET NOT NULL;

-- 2. Asal-usul baris. Default 'manual' supaya seluruh baris lama (semuanya
--    hasil input manual) tidak berubah artinya, dan supaya upsert worker bisa
--    MENOLAK menimpa entri manual — lihat klausa WHERE di FTWRepo.UpsertSynced.
ALTER TABLE ftw_logs ADD COLUMN IF NOT EXISTS source VARCHAR(10) NOT NULL DEFAULT 'manual';
ALTER TABLE ftw_logs DROP CONSTRAINT IF EXISTS ftw_logs_source_check;
ALTER TABLE ftw_logs ADD CONSTRAINT ftw_logs_source_check CHECK (source IN ('manual', 'sync'));

-- summaries.id di database sumber. Hanya untuk penelusuran ("baris ini berasal
-- dari summary mana"), SENGAJA bukan kunci unik — lihat catatan langkah 3.
ALTER TABLE ftw_logs ADD COLUMN IF NOT EXISTS source_summary_id BIGINT;

-- 3. Satu baris per (karyawan, tanggal, shift).
--    Sumber bisa punya BEBERAPA baris summaries untuk kombinasi yang sama
--    (kiriman ulang, sleep_type berbeda) — DISTINCT ON (s.id) di query sumber
--    hanya meredam penggandaan akibat LEFT JOIN employees, bukan dedup per
--    karyawan. Kunci unik di sini memakai (nik, tanggal, shift) dan bukan
--    source_summary_id karena konsumen lokal mengasumsikan satu baris per
--    karyawan per hari: fleet_repo.go mem-map ftwUnfit[nik] (baris terakhir
--    menang) dan dashboard_service.go menghitung setiap baris. Pemilihan
--    pemenang dilakukan di query worker: summary_id terbesar.
DELETE FROM ftw_logs
WHERE id IN (
    SELECT id FROM (
        SELECT id,
               ROW_NUMBER() OVER (
                   PARTITION BY employee_nik, log_date, shift
                   ORDER BY submitted_at DESC, id DESC
               ) AS rn
        FROM ftw_logs
        WHERE employee_nik IS NOT NULL
    ) ranked
    WHERE ranked.rn > 1
);

-- Partial index: baris warisan tanpa NIK dibiarkan apa adanya daripada
-- dihapus. Baris seperti itu memang tidak pernah tampil di FE (semua jalur
-- baca ftw_logs menjoin employees lewat nik), dan worker tidak akan pernah
-- membuatnya — NIK kosong disaring sebelum insert.
CREATE UNIQUE INDEX IF NOT EXISTS uq_ftw_logs_nik_date_shift
    ON ftw_logs (employee_nik, log_date, shift)
    WHERE employee_nik IS NOT NULL;

-- 4. Watermark penarikan inkremental.
CREATE TABLE IF NOT EXISTS ftw_sync_state (
    source VARCHAR(50) PRIMARY KEY,
    -- Jam dinding server SUMBER (WITA), BUKAN UTC: summaries.updated_at
    -- bertipe timestamp tanpa zona, jadi pembandingnya harus setara.
    last_watermark TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 5. Jejak audit tiap tarikan — supaya saat data hari ini kosong pertanyaannya
--    bisa dijawab tanpa menebak.
CREATE TABLE IF NOT EXISTS ftw_sync_runs (
    id SERIAL PRIMARY KEY,
    source VARCHAR(50) NOT NULL,
    started_at TIMESTAMP WITH TIME ZONE NOT NULL,
    finished_at TIMESTAMP WITH TIME ZONE,
    watermark_from TIMESTAMP,
    watermark_to TIMESTAMP,
    rows_fetched INTEGER NOT NULL DEFAULT 0,
    rows_upserted INTEGER NOT NULL DEFAULT 0,
    rows_skipped INTEGER NOT NULL DEFAULT 0,
    status VARCHAR(20) NOT NULL DEFAULT 'running',
    error TEXT
);
CREATE INDEX IF NOT EXISTS idx_ftw_sync_runs_started ON ftw_sync_runs (source, started_at DESC);
