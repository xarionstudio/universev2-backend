package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"universev/internal/model"
)

// FTWSourceRepo membaca tabel public.summaries di database wearable.
// SEMUA operasinya read-only.
type FTWSourceRepo struct {
	db *gorm.DB
}

func NewFTWSourceRepo(db *gorm.DB) *FTWSourceRepo {
	return &FTWSourceRepo{db: db}
}

// ftwSourceQuery menarik kiriman Fit-To-Work yang berubah sejak watermark.
//
// Dua lapis DISTINCT ON, masing-masing menyelesaikan masalah berbeda:
//
//  1. Lapis dalam, DISTINCT ON (s.id): LEFT JOIN ke employees memakai OR
//     (cocok lewat employee_id ATAU lewat user_id saat employee_id NULL),
//     sehingga satu summary bisa berpasangan dengan lebih dari satu employee.
//     Ini meredam penggandaan itu; e.id jadi tie-breaker deterministik.
//
//  2. Lapis luar, DISTINCT ON (nik, log_date, shift): satu karyawan bisa
//     punya BEBERAPA summaries untuk hari & shift yang sama (kiriman ulang,
//     sleep_type berbeda). ftw_logs hanya menampung satu baris per kombinasi
//     itu, jadi pemenangnya dipilih di sini: summary_id TERBESAR = kiriman
//     terbaru. Wajib: tanpa lapis ini, satu perintah INSERT ... ON CONFLICT
//     akan menyentuh baris hasil yang sama dua kali dan Postgres menolaknya.
//
// Predikat send_date dipertahankan agar index parsial di sumber
// (summaries_send_date_employee_not_deleted_idx) tetap terpakai; filter
// watermark sendirian akan seq-scan karena updated_at tidak ber-index.
//
// changed_at memakai GREATEST(COALESCE(...)) karena updated_at dan created_at
// keduanya NULLABLE di sumber — perbandingan langsung `updated_at > $3` akan
// diam-diam membuang baris yang kolomnya belum pernah diisi.
const ftwSourceQuery = `
SELECT DISTINCT ON (t.nik, t.log_date, t.shift)
       t.summary_id, t.nik, t.log_date, t.shift,
       t.sleep_minutes, t.send_time, t.submitted_at, t.changed_at
FROM (
    SELECT DISTINCT ON (s.id)
           s.id                            AS summary_id,
           e.code                          AS nik,
           s.send_date::text               AS log_date,
           CASE WHEN s.send_time < TIME '12:00:00'
                THEN 'pagi' ELSE 'malam' END AS shift,
           s.sleep                         AS sleep_minutes,
           to_char(s.send_time, 'HH24:MI') AS send_time,
           s.fit_to_work_submitted_at      AS submitted_at,
           GREATEST(
               COALESCE(s.updated_at, s.created_at, s.fit_to_work_submitted_at),
               s.fit_to_work_submitted_at
           )                               AS changed_at
    FROM summaries s
    LEFT JOIN employees e
           ON (e.id = s.employee_id
            OR (e.user_id = s.user_id AND s.employee_id IS NULL))
          AND e.deleted_at IS NULL
    WHERE s.deleted_at IS NULL
      AND s.send_date BETWEEN ?::date AND ?::date
      AND s.fit_to_work_submitted_at IS NOT NULL
      AND s.send_time IS NOT NULL
      AND e.code IS NOT NULL
      AND e.code <> ''
      AND GREATEST(
              COALESCE(s.updated_at, s.created_at, s.fit_to_work_submitted_at),
              s.fit_to_work_submitted_at
          ) > ?::timestamp
    ORDER BY s.id, e.id
) t
ORDER BY t.nik, t.log_date, t.shift, t.summary_id DESC`

// FetchChanged mengembalikan baris sumber yang berubah setelah `since`,
// dibatasi pada rentang tanggal [dateFrom, dateTo] (format YYYY-MM-DD).
// `since` adalah jam dinding server sumber (WITA), bukan UTC.
func (r *FTWSourceRepo) FetchChanged(ctx context.Context, dateFrom, dateTo string, since time.Time) ([]model.FTWSourceRow, error) {
	var rows []model.FTWSourceRow
	err := r.db.WithContext(ctx).
		Raw(ftwSourceQuery, dateFrom, dateTo, since.Format("2006-01-02 15:04:05")).
		Scan(&rows).Error
	return rows, err
}
