package repository

import (
	"gorm.io/gorm"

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
}

const ftwJoinSelect = "ftw_logs.*, employees.name AS emp_name, employees.dept AS emp_dept"

func ftwRows(results []ftwJoinResult) []model.FTWRecord {
	logs := make([]model.FTWRecord, len(results))
	for i, res := range results {
		rec := res.FTWRecord
		rec.Name = res.EmpName
		rec.Dept = res.EmpDept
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
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik")

	// Apply shared filter (NIK handled as employee_nik via filter.Apply)
	q = filter.Apply(q, f, filter.Options{
		SearchColumns: []string{"employees.name", "ftw_logs.employee_nik"},
		DateColumn:    "ftw_logs.log_date",
		StatusColumn:  "ftw_logs.status",
		DeptColumn:    "employees.dept",
	})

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

func (r *FTWRepo) Submit(rec *model.FTWRecord) error {
	// Status/RestHours/CanWork are pre-computed by the handler/service
	// using dynamic business rules. Do not recompute here with hardcoded values.
	return r.db.Create(rec).Error
}

func (r *FTWRepo) GetHistory(nik string, days int) ([]model.FTWRecord, error) {
	var results []ftwJoinResult
	q := r.db.Table("ftw_logs").
		Select(ftwJoinSelect).
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik").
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
		Joins("LEFT JOIN employees ON ftw_logs.employee_nik = employees.nik")

	q = filter.Apply(q, f, filter.Options{
		SearchColumns: []string{"employees.name", "ftw_logs.employee_nik"},
		DateColumn:    "ftw_logs.log_date",
		StatusColumn:  "ftw_logs.status",
		DeptColumn:    "employees.dept",
	})

	err := q.Order("ftw_logs.log_date DESC, employees.name ASC").Scan(&results).Error
	if err != nil {
		return nil, err
	}
	return ftwRows(results), nil
}
