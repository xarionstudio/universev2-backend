-- Identitas akun beralih dari email ke NIK: login dan pendaftaran memakai
-- NIK (9 digit), email tinggal data kontak opsional.
--
-- 1. email: lepas NOT NULL dan UNIQUE bawaan tabel; ganti dengan unique
--    parsial case-insensitive yang mengabaikan email kosong (ExistsByEmail
--    memang membandingkan LOWER(email)).
-- 2. nik: NIK kosong ('') sisa pembuatan akun lama dinormalkan ke NULL dulu
--    (NULL dianggap berbeda oleh unique index, '' tidak), lalu pasang unique.
--    Bila DB berisi NIK kembar sungguhan, CREATE UNIQUE INDEX gagal dengan
--    pesan Postgres yang menyebut NIK-nya — bereskan lewat menu Users, lalu
--    restart backend agar migrasi ini dijalankan ulang (berkas ini satu
--    transaksi implisit, jadi tidak ada keadaan setengah jadi).
ALTER TABLE users ALTER COLUMN email DROP NOT NULL;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_email_key;
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_email
    ON users (LOWER(email)) WHERE email IS NOT NULL AND email <> '';

UPDATE users SET nik = NULL WHERE nik = '';
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_nik ON users (nik);
