-- NOT NULL + UNIQUE email tidak dipasang kembali: setelah up, baris tanpa
-- email sudah bisa ada dan pemasangan ulang akan gagal. Down ini hanya
-- melepas kedua index baru.
DROP INDEX IF EXISTS uq_users_nik;
DROP INDEX IF EXISTS uq_users_email;
