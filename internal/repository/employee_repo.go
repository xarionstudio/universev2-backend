package repository

import (
	"gorm.io/gorm"

	"universev/internal/model"
	"universev/pkg/filter"
	"universev/pkg/pagination"
)

type EmployeeRepo struct {
	db *gorm.DB
}

func NewEmployeeRepo(db *gorm.DB) *EmployeeRepo {
	return &EmployeeRepo{db: db}
}

// ── Pending Registrasi (impor karyawan yang ditahan) ─────────────────────

func (r *EmployeeRepo) ListPending() ([]model.PendingRegistration, error) {
	var rows []model.PendingRegistration
	err := r.db.Order("created_at DESC, id DESC").Find(&rows).Error
	return rows, err
}

// UpsertPending: satu baris per NIK — impor ulang NIK yang sama memperbarui
// entri pending-nya, bukan menumpuk kembaran.
func (r *EmployeeRepo) UpsertPending(p *model.PendingRegistration) error {
	r.db.Where("nik = ?", p.NIK).Delete(&model.PendingRegistration{})
	return r.db.Create(p).Error
}

func (r *EmployeeRepo) GetPendingByID(id uint) (*model.PendingRegistration, error) {
	var row model.PendingRegistration
	if err := r.db.First(&row, id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *EmployeeRepo) UpdatePending(row *model.PendingRegistration) error {
	return r.db.Save(row).Error
}

func (r *EmployeeRepo) DeletePending(id uint) error {
	return r.db.Delete(&model.PendingRegistration{}, id).Error
}

// DeletePendingByNIK: impor yang akhirnya berhasil menutup entri pending-nya.
func (r *EmployeeRepo) DeletePendingByNIK(nik string) {
	r.db.Where("nik = ?", nik).Delete(&model.PendingRegistration{})
}

func (r *EmployeeRepo) List(dept, status, search string) ([]model.Employee, error) {
	var employees []model.Employee
	q := r.db.Preload("Komp")

	if dept != "" {
		q = q.Where("dept = ?", dept)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if search != "" {
		q = q.Where("name ILIKE ? OR nik ILIKE ?", "%"+search+"%", "%"+search+"%")
	}

	err := q.Order("name ASC").Find(&employees).Error
	return employees, err
}

func (r *EmployeeRepo) GetByNIK(nik string) (*model.Employee, error) {
	var emp model.Employee
	err := r.db.Preload("Komp").Where("nik = ?", nik).First(&emp).Error
	if err != nil {
		return nil, err
	}
	return &emp, nil
}

func (r *EmployeeRepo) Create(emp *model.Employee) error {
	// Convert empty strings to NULL for date fields to avoid PostgreSQL errors
	// GORM will skip fields with empty strings, so we use a map to set NULL explicitly
	updates := map[string]interface{}{
		"nik": emp.NIK, "name": emp.Name, "dept": emp.Dept, "pos": emp.Pos,
		"simper": emp.Simper, "status": emp.Status, "company": emp.Company,
		"equip_type": emp.Equip, "join_date": nullIfEmpty(emp.Join),
		"exp_date": nullIfEmpty(emp.Exp), "license_type": emp.License,
		"mcu_status": emp.MCU, "med_history": emp.Medis, "med_monitor": emp.MedMonitor,
		"blood_type": emp.Blood,
		"bpjs_no":    emp.BPJS, "mess_name": emp.Mess, "room_no": emp.Kamar,
		"phone": emp.HP, "emergency_contact": emp.Emergency, "photo_url": emp.Foto,
		"simper_exp": nullIfEmpty(emp.SimperExp),
	}
	return r.db.Model(&model.Employee{}).Create(updates).Error
}

// nullIfEmpty returns nil if the string is empty, otherwise returns the string
func nullIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func (r *EmployeeRepo) Update(nik string, emp *model.Employee) error {
	// Mirror Create: empty date strings must become NULL, or PostgreSQL
	// rejects the write (SQLSTATE 22007) and rows with optional dates left
	// blank can never be edited again.
	updates := map[string]interface{}{
		"name": emp.Name, "dept": emp.Dept, "pos": emp.Pos,
		"simper": emp.Simper, "simper_exp": nullIfEmpty(emp.SimperExp),
		"status": emp.Status, "company": emp.Company, "equip_type": emp.Equip,
		"join_date": nullIfEmpty(emp.Join), "exp_date": nullIfEmpty(emp.Exp),
		"license_type": emp.License, "mcu_status": emp.MCU,
		"med_history": emp.Medis, "med_monitor": emp.MedMonitor,
		"blood_type": emp.Blood, "bpjs_no": emp.BPJS,
		"mess_name": emp.Mess, "room_no": emp.Kamar, "phone": emp.HP,
		"emergency_contact": emp.Emergency, "photo_url": emp.Foto,
	}
	return r.db.Model(&model.Employee{}).Where("nik = ?", nik).Updates(updates).Error
}

func (r *EmployeeRepo) Delete(nik string) error {
	return r.db.Where("nik = ?", nik).Delete(&model.Employee{}).Error
}

func (r *EmployeeRepo) GetCompetencies(nik string) ([]model.Competency, error) {
	var comps []model.Competency
	err := r.db.Joins("JOIN employees ON employees.id = employee_competencies.employee_id").
		Where("employees.nik = ?", nik).Find(&comps).Error
	return comps, err
}

func (r *EmployeeRepo) UpdateCompetencies(nik string, comps []model.Competency) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var emp model.Employee
		if err := tx.Where("nik = ?", nik).First(&emp).Error; err != nil {
			return err
		}
		if err := tx.Where("employee_id = ?", emp.ID).Delete(&model.Competency{}).Error; err != nil {
			return err
		}
		for i := range comps {
			comps[i].EmployeeID = emp.ID
		}
		if len(comps) > 0 {
			if err := tx.Create(&comps).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *EmployeeRepo) UpdatePhoto(nik string, photoURL string) error {
	return r.db.Model(&model.Employee{}).Where("nik = ?", nik).Update("photo_url", photoURL).Error
}

func (r *EmployeeRepo) ListPaginated(f filter.Params, p pagination.Params) ([]model.Employee, int64, error) {
	var employees []model.Employee
	var total int64

	q := r.db.Model(&model.Employee{}).Preload("Komp")
	q = filter.Apply(q, f, filter.Options{
		SearchColumns: []string{"employees.name", "employees.nik"},
		DateColumn:    "employees.join_date",
		StatusColumn:  "employees.status",
		DeptColumn:    "employees.dept",
	})

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := q.Order("name ASC").Limit(p.PerPage).Offset(p.Offset()).Find(&employees).Error
	return employees, total, err
}
