package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"universev/internal/model"
	"universev/pkg/filter"
	"universev/pkg/pagination"
)

type FTWRepo struct {
	db *gorm.DB
}

func NewFTWRepo(db *gorm.DB) *FTWRepo {
	return &FTWRepo{db: db}
}

// Name/Dept di FTWRecord bertag gorm:"-" (bukan kolom ftw_logs), jadi GORM
// TIDAK mengisinya dari hasil join — persis bug logRow SyncAttendanceBoard
// dulu. Polanya sama dengan attendanceJoinResult: scan alias emp_name/emp_dept
// ke wrapper, lalu disalin ke record.
type ftwJoinResult struct {
	model.FTWRecord
	EmpName string `gorm:"column:emp_name"`
	EmpDept string `gorm:"column:emp_dept"`
	AttSt   string `gorm:"column:att_st"`
}

const ftwJoinSelect = "ftw_logs.*, employees.name AS emp_name, employees.dept AS emp_dept, att.status AS att_st"

// Join absensi pada (nik, tanggal log) — unik sejak migrasi 000019, jadi
// hasilnya paling banyak satu baris; dasarnya derivasi status "spare".
const ftwAttJoin = "LEFT JOIN attendance_logs att ON att.employee_nik = ftw_logs.employee_nik AND att.attendance_date = ftw_logs.log_date"

// ftwRows menyalin hasil join ke record + MENURUNKAN status "spare":
// fit yang PUNYA data absen (hadir/terlambat) pada tanggal itu berarti boleh
// mengoperasikan unit → "spare". Nilai tersimpan tetap "fit" — absensi bisa
// datang setelah submit, jadi derivasi wajib saat baca, bukan saat tulis.
func ftwRows(results []ftwJoinResult) []model.FTWRecord {
	logs := make([]model.FTWRecord, len(results))
	for i, res := range results {
		rec := res.FTWRecord
		rec.Name = res.EmpName
		rec.Dept = res.EmpDept
		if rec.St == model.FTWStatusFit &&
			(res.AttSt == "hadir" || res.AttSt == "terlambat") {
			rec.St = model.FTWStatusSpare
		}
		logs[i] = rec
	}
	return logs
}

// GetTodayLogs returns FTW records for a specific date (non-paginated, kept for backward compat).
func (r *FTWRepo) GetTodayLogs(date string) ([]model.FTWRecord, error) {
	var results []ftwJoinResult
	err := r.db.Table("ftw_logs").
		Select(ftwJoinSelect).
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik").
		Joins(ftwAttJoin).
		Where("ftw_logs.log_date = ?", date).
		Order("ftw_logs.submitted_at DESC").
		Scan(&results).Error
	if err != nil {
		return nil, err
	}
	return ftwRows(results), nil
}

// GetLogsPaginated returns a paginated + filtered page of FTW records.
// Supported filter fields: Status (exact), NIK (exact), DateFrom/DateTo on log_date, Dept via join.
func (r *FTWRepo) GetLogsPaginated(f filter.Params, p pagination.Params) ([]model.FTWRecord, int64, error) {
	var results []ftwJoinResult
	var total int64

	q := r.db.Model(&model.FTWRecord{}).
		Select(ftwJoinSelect).
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik").
		Joins(ftwAttJoin)

	// Apply shared filter (NIK handled as employee_nik via filter.Apply)
	q = applyFtwFilter(q, f)

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := q.Order("ftw_logs.submitted_at DESC").
		Limit(p.PerPage).Offset(p.Offset()).
		Scan(&results).Error
	if err != nil {
		return nil, 0, err
	}
	return ftwRows(results), total, nil
}

// Submit menulis satu entri FTW manual.
//
// Sejak migrasi 000027 ftw_logs punya unique index (nik, tanggal, shift),
// jadi Create polos akan gagal 500 pada submit kedua untuk kombinasi yang
// sama. Perilaku yang benar adalah KOREKSI: entri terbaru menggantikan yang
// lama, dan source-nya dikunci ke 'manual' supaya tarikan terjadwal
// berikutnya tidak menimpanya kembali (lihat UpsertSynced).
func (r *FTWRepo) Submit(rec *model.FTWRecord) error {
	// Status/RestHours/CanWork are pre-computed by the handler/service
	// using dynamic business rules. Do not recompute here with hardcoded values.
	rec.Source = "manual"
	if rec.SubmittedAt.IsZero() {
		// Kolomnya DEFAULT CURRENT_TIMESTAMP di SQL, tapi GORM tetap
		// mengirim nilai nol untuk field time.Time biasa sehingga default-nya
		// tidak pernah terpakai — dan submitted_at adalah kunci pengurutan
		// GetTodayLogs/GetLogsPaginated.
		rec.SubmittedAt = time.Now()
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "employee_nik"}, {Name: "log_date"}, {Name: "shift"},
		},
		TargetWhere: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "employee_nik IS NOT NULL"},
		}},
		DoUpdates: clause.AssignmentColumns([]string{
			"sleep_minutes", "sleep_formatted", "status", "rest_hours",
			"can_work", "send_time", "submitted_at", "source",
		}),
	}).Create(rec).Error
}

// applyFtwFilter memasang filter bersama; status "fit"/"spare" TIDAK bisa
// difilter kolom tersimpan (spare = turunan fit+absen), jadi keduanya
// diterjemahkan ke kondisi join absensi.
func applyFtwFilter(q *gorm.DB, f filter.Params) *gorm.DB {
	derived := f.Status == "fit" || f.Status == "spare"
	st := f.Status
	if derived {
		f.Status = ""
	}
	q = filter.Apply(q, f, filter.Options{
		SearchColumns: []string{"employees.name", "ftw_logs.employee_nik"},
		DateColumn:    "ftw_logs.log_date",
		StatusColumn:  "ftw_logs.status",
		DeptColumn:    "employees.dept",
		/* join attendance_logs membuat employee_nik ambigu — wajib qualified */
		NIKColumn: "ftw_logs.employee_nik",
	})
	if st == "spare" {
		q = q.Where("ftw_logs.status = ? AND att.status IN ('hadir','terlambat')", string(model.FTWStatusFit))
	} else if st == "fit" {
		q = q.Where("ftw_logs.status = ? AND (att.status IS NULL OR att.status NOT IN ('hadir','terlambat'))", string(model.FTWStatusFit))
	}
	return q
}

func (r *FTWRepo) GetHistory(nik string, days int) ([]model.FTWRecord, error) {
	var results []ftwJoinResult
	q := r.db.Table("ftw_logs").
		Select(ftwJoinSelect).
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik").
		Joins(ftwAttJoin).
		Where("ftw_logs.employee_nik = ?", nik).
		Order("ftw_logs.log_date DESC")
	if days > 0 {
		q = q.Limit(days)
	}
	if err := q.Scan(&results).Error; err != nil {
		return nil, err
	}
	return ftwRows(results), nil
}

// GetAllFiltered returns all FTW records matching a filter (used for Excel export, no page limit).
func (r *FTWRepo) GetAllFiltered(f filter.Params) ([]model.FTWRecord, error) {
	var results []ftwJoinResult
	q := r.db.Model(&model.FTWRecord{}).
		Select(ftwJoinSelect).
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik").
		Joins(ftwAttJoin)

	q = applyFtwFilter(q, f)

	err := q.Order("ftw_logs.log_date DESC, employees.name ASC").Scan(&results).Error
	if err != nil {
		return nil, err
	}
	return ftwRows(results), nil
}

// UpsertSynced menulis batch hasil penarikan terjadwal ke ftw_logs.
//
// Kunci konfliknya (employee_nik, log_date, shift) memakai unique index
// PARSIAL dari migrasi 000027, jadi TargetWhere-nya wajib menyalin predikat
// index tersebut — tanpa itu Postgres tidak bisa memilih index mana yang
// dimaksud dan ON CONFLICT gagal.
//
// Klausa Where pada DO UPDATE menjaga entri manual: baris yang sudah ada
// dengan source='manual' dibiarkan utuh, insert-nya lewat tanpa error.
// Artinya operator yang mengoreksi lewat POST /api/ftw/submit tidak akan
// ditimpa balik oleh tick berikutnya.
//
// Pemanggil WAJIB memastikan tidak ada dua baris dengan kunci sama di dalam
// satu batch (query sumber sudah men-dedup lewat DISTINCT ON); satu perintah
// INSERT ... ON CONFLICT tidak boleh menyentuh baris hasil yang sama dua kali.
func (r *FTWRepo) UpsertSynced(recs []model.FTWRecord) (int, error) {
	if len(recs) == 0 {
		return 0, nil
	}
	res := r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "employee_nik"}, {Name: "log_date"}, {Name: "shift"},
		},
		TargetWhere: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "employee_nik IS NOT NULL"},
		}},
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "ftw_logs.source = ?", Vars: []interface{}{"sync"}},
		}},
		DoUpdates: clause.AssignmentColumns([]string{
			"sleep_minutes", "sleep_formatted", "status", "rest_hours",
			"can_work", "send_time", "submitted_at", "source_summary_id",
		}),
	}).CreateInBatches(recs, 200)

	return int(res.RowsAffected), res.Error
}

// ListEmployeeNIKs mengembalikan seluruh NIK karyawan, dipakai worker sync
// untuk menyaring baris sumber yang NIK-nya belum terdaftar di sini sebelum
// menabrak pelanggaran foreign key.
func (r *FTWRepo) ListEmployeeNIKs() ([]string, error) {
	var niks []string
	err := r.db.Table("employees").Where("nik IS NOT NULL AND nik <> ''").Pluck("nik", &niks).Error
	return niks, err
}
