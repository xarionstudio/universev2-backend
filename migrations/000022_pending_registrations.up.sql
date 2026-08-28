-- Pending Registrasi: baris impor Excel karyawan yang DITAHAN karena
-- departemennya tidak dikenal sistem (daftar terkontrol auth_form_options
-- kind='department'). Ditampilkan di menu Karyawan → Pending Registrasi.
--
-- nik UNIQUE: impor ulang NIK yang sama MEMPERBARUI entri pending-nya
-- (upsert di kode), dan impor yang akhirnya berhasil menghapusnya — daftar
-- ini selalu keadaan terakhir, bukan tumpukan riwayat.
CREATE TABLE IF NOT EXISTS pending_registrations (
    id SERIAL PRIMARY KEY,
    nik VARCHAR(50) NOT NULL,
    name VARCHAR(150) NOT NULL,
    dept VARCHAR(100) NOT NULL DEFAULT '',
    pos VARCHAR(100) NOT NULL DEFAULT '',
    reason VARCHAR(200) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_pending_registrations_nik
    ON pending_registrations (nik);
