-- Menjamin satu baris absensi per (karyawan, tanggal).
--
-- attendance_logs selama ini hanya ber-PK id: semua jalur tulisnya
-- (RecordScanWithTimestamp, RecordCheckIn/Out, SyncAttendanceBoard) adalah
-- read-modify-write tanpa kunci, jadi dua request serentak bisa sama-sama
-- tidak menemukan baris lalu sama-sama INSERT — baris kembar permanen yang
-- membuat karyawan tampil dua kali di papan dengan status yang balapan.
--
-- Tiga langkah, satu transaksi implisit (runner mengeksekusi berkas ini
-- dalam satu Exec):
--   1-2. Lipat nilai FIRST/LAST lintas kembaran ke SEMUA baris grupnya —
--        check_in paling awal dan check_out paling akhir berikut label
--        mesinnya (semantik applyScanFirstLast; 'HH:MM' zero-padded aman
--        dibandingkan sebagai teks). Kembaran hasil balapan bisa saling
--        melengkapi (satu hanya punya check_in, satunya hanya check_out —
--        mis. scan mesin vs checkout manual), jadi menghapus tanpa merge
--        akan membuang satu-satunya salinan jam tersebut.
--   3.   Hapus kembarannya (setelah merge isinya identik; pemenang = id
--        terkecil), lalu pasang unique index-nya.
-- Kalah-balapan INSERT setelah ini ditangani kode Go dengan jatuh ke jalur
-- UPDATE (isUniqueViolationErr di attendance_repo).

UPDATE attendance_logs AS k
SET check_in         = d.check_in,
    check_in_machine = d.check_in_machine
FROM (
    SELECT DISTINCT ON (employee_nik, attendance_date)
           employee_nik, attendance_date, check_in, check_in_machine
    FROM attendance_logs
    WHERE employee_nik IS NOT NULL
      AND check_in IS NOT NULL AND check_in <> ''
    ORDER BY employee_nik, attendance_date, check_in ASC, id ASC
) AS d
WHERE k.employee_nik = d.employee_nik
  AND k.attendance_date = d.attendance_date
  AND (k.check_in IS NULL OR k.check_in = '' OR k.check_in > d.check_in);

UPDATE attendance_logs AS k
SET check_out         = d.check_out,
    check_out_machine = d.check_out_machine
FROM (
    SELECT DISTINCT ON (employee_nik, attendance_date)
           employee_nik, attendance_date, check_out, check_out_machine
    FROM attendance_logs
    WHERE employee_nik IS NOT NULL
      AND check_out IS NOT NULL AND check_out <> ''
    ORDER BY employee_nik, attendance_date, check_out DESC, id ASC
) AS d
WHERE k.employee_nik = d.employee_nik
  AND k.attendance_date = d.attendance_date
  AND (k.check_out IS NULL OR k.check_out = '' OR k.check_out < d.check_out);

DELETE FROM attendance_logs
WHERE id IN (
    SELECT id FROM (
        SELECT id,
               ROW_NUMBER() OVER (
                   PARTITION BY employee_nik, attendance_date
                   ORDER BY id ASC
               ) AS rn
        FROM attendance_logs
        WHERE employee_nik IS NOT NULL
    ) ranked
    WHERE ranked.rn > 1
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_attendance_logs_nik_date
    ON attendance_logs (employee_nik, attendance_date);
