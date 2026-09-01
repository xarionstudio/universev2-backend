package service

import (
	"fmt"
	"strings"

	"universev/internal/dto"
	"universev/internal/export"
	"universev/internal/model"
	internalpkg "universev/internal/pkg"
	"universev/internal/repository"
	"universev/pkg/filter"
	"universev/pkg/pagination"
)

// EmployeeService handles employee business logic
type EmployeeService struct {
	repo *repository.EmployeeRepo
	// Daftar resmi Posisi/Departemen (auth_form_options) — dipakai impor:
	// departemen divalidasi, posisi baru dibuat otomatis. Boleh nil (mis.
	// test lama); impor lalu berperilaku seperti dulu tanpa kedua fitur itu.
	settingsRepo *repository.SettingsRepo
}

// NewEmployeeService creates a new EmployeeService
func NewEmployeeService(repo *repository.EmployeeRepo, settingsRepo *repository.SettingsRepo) *EmployeeService {
	return &EmployeeService{repo: repo, settingsRepo: settingsRepo}
}

// GetEmployees returns a list of employees with optional filters
func (s *EmployeeService) GetEmployees(dept, status, search string) ([]model.Employee, error) {
	return s.repo.List(dept, status, search)
}

// GetEmployeeByNIK returns a single employee by NIK
func (s *EmployeeService) GetEmployeeByNIK(nik string) (*model.Employee, error) {
	if !internalpkg.IsValidNIK(nik) {
		return nil, fmt.Errorf("NIK must contain digits only")
	}
	emp, err := s.repo.GetByNIK(nik)
	if err != nil {
		return nil, fmt.Errorf("employee not found")
	}
	return emp, nil
}

// normalizeMedMonitor memvalidasi Tingkat Pantau riwayat medis — kolomnya
// ber-CHECK constraint ('', low, medium, high), jadi nilai liar harus ditolak
// di sini dengan pesan yang bisa dipetakan handler ke 422.
func normalizeMedMonitor(v string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(v))
	switch m {
	case "", "low", "medium", "high":
		return m, nil
	}
	return "", fmt.Errorf("invalid monitoring level: must be low, medium, or high")
}

// CreateEmployee creates a new employee. allowMedical = pemanggil memegang
// modul RBAC `medical` level manage; tanpa itu Riwayat Medis (medis +
// medMonitor) dari payload DIABAIKAN — bukan error, supaya klien lama yang
// mengirim field kosong tidak tertolak.
func (s *EmployeeService) CreateEmployee(req dto.CreateEmployeeRequest, allowMedical bool) (*model.Employee, error) {
	if !internalpkg.IsValidNIK(req.NIK) {
		return nil, fmt.Errorf("NIK must contain digits only")
	}
	if internalpkg.IsTrimmedEmpty(req.Name) {
		return nil, fmt.Errorf("name is required")
	}
	existing, _ := s.repo.GetByNIK(req.NIK)
	if existing != nil {
		return nil, fmt.Errorf("employee with this NIK already exists")
	}

	dept := internalpkg.UpperTrim(req.Dept)
	pos := internalpkg.UpperTrim(req.Pos)
	if err := s.ensureDeptPos(dept, pos); err != nil {
		return nil, err
	}

	if req.Status != "" && req.Status != "aktif" && req.Status != "cuti" && req.Status != "nonaktif" {
		return nil, fmt.Errorf("invalid status: must be aktif, cuti, or nonaktif")
	}
	// Default status to "aktif" if not provided (DB CHECK constraint requires aktif|cuti|nonaktif)
	status := req.Status
	if status == "" {
		status = "aktif"
	}

	medis, medMonitor := "", ""
	if allowMedical {
		mm, merr := normalizeMedMonitor(req.MedMonitor)
		if merr != nil {
			return nil, merr
		}
		medis, medMonitor = req.Medis, mm
	}

	newEmp := &model.Employee{
		NIK:    req.NIK,
		Name:   internalpkg.UpperTrim(req.Name),
		Dept:   dept,
		Pos:    pos,
		Simper: req.Simper, SimperExp: req.SimperExp, Status: status,
		Company: req.Company, Equip: req.Equip, Join: req.Join, Exp: req.Exp,
		License: req.License, MCU: req.MCU,
		Medis: medis, MedMonitor: medMonitor, Blood: req.Blood,
		BPJS: req.BPJS, Mess: req.Mess, Kamar: req.Kamar, HP: req.HP,
		Emergency: req.Emergency, Foto: req.Foto,
	}
	if err := s.repo.Create(newEmp); err != nil {
		return nil, fmt.Errorf("failed to create employee: %w", err)
	}
	return newEmp, nil
}

// UpdateEmployee updates an existing employee. Tanpa allowMedical, Riwayat
// Medis TIDAK diambil dari payload melainkan dipertahankan dari baris
// tersimpan — PUT menimpa semua kolom, jadi mengabaikan saja berarti
// admin non-medical menghapus catatan medis diam-diam.
func (s *EmployeeService) UpdateEmployee(nik string, req dto.UpdateEmployeeRequest, allowMedical bool) error {
	if !internalpkg.IsValidNIK(nik) {
		return fmt.Errorf("NIK must contain digits only")
	}

	existing, err := s.repo.GetByNIK(nik)
	if err != nil || existing == nil {
		return fmt.Errorf("employee not found")
	}

	if internalpkg.IsTrimmedEmpty(req.Name) {
		return fmt.Errorf("name is required")
	}

	dept := internalpkg.UpperTrim(req.Dept)
	pos := internalpkg.UpperTrim(req.Pos)
	if err := s.ensureDeptPos(dept, pos); err != nil {
		return err
	}

	if req.Status != "" && req.Status != "aktif" && req.Status != "cuti" && req.Status != "nonaktif" {
		return fmt.Errorf("invalid status: must be aktif, cuti, or nonaktif")
	}
	// Default status to "aktif" if not provided (DB CHECK constraint requires aktif|cuti|nonaktif)
	status := req.Status
	if status == "" {
		status = "aktif"
	}

	medis, medMonitor := existing.Medis, existing.MedMonitor
	if allowMedical {
		mm, merr := normalizeMedMonitor(req.MedMonitor)
		if merr != nil {
			return merr
		}
		medis, medMonitor = req.Medis, mm
	}

	emp := &model.Employee{
		Name:   internalpkg.UpperTrim(req.Name),
		Dept:   dept,
		Pos:    pos,
		Simper: req.Simper, SimperExp: req.SimperExp, Status: status,
		Company: req.Company, Equip: req.Equip, Join: req.Join, Exp: req.Exp,
		License: req.License, MCU: req.MCU,
		Medis: medis, MedMonitor: medMonitor, Blood: req.Blood,
		BPJS: req.BPJS, Mess: req.Mess, Kamar: req.Kamar, HP: req.HP,
		Emergency: req.Emergency, Foto: req.Foto,
	}
	return s.repo.Update(nik, emp)
}

// ensureDeptPos memvalidasi departemen & posisi terhadap auth_form_options —
// sumber yang sama dengan Settings → Halaman Auth dan impor Excel.
// Departemen wajib sudah terdaftar; posisi baru ikut dibuat otomatis
// (aturan impor Excel), agar dropdown admin dan API tetap selaras.
func (s *EmployeeService) ensureDeptPos(dept, pos string) error {
	if dept == "" {
		return fmt.Errorf("department is required")
	}
	if pos == "" {
		return fmt.Errorf("position is required")
	}
	if s.settingsRepo == nil {
		return nil
	}
	if !s.authOptionSet("department")[dept] {
		return fmt.Errorf("department is not recognized")
	}
	if !s.authOptionSet("position")[pos] {
		if cerr := s.settingsRepo.CreateAuthOption(&model.AuthFormOption{
			Kind:   "position",
			Name:   pos,
			Active: true,
		}); cerr != nil {
			// unique race: opsi sudah ada — anggap sah; error lain ditolak
			if !s.authOptionSet("position")[pos] {
				return fmt.Errorf("position is not recognized")
			}
		}
	}
	return nil
}

// DeleteEmployee deletes an employee by NIK
func (s *EmployeeService) DeleteEmployee(nik string) error {
	if !internalpkg.IsValidNIK(nik) {
		return fmt.Errorf("NIK must contain digits only")
	}

	existing, err := s.repo.GetByNIK(nik)
	if err != nil || existing == nil {
		return fmt.Errorf("employee not found")
	}

	return s.repo.Delete(nik)
}

// GetCompetencies returns competencies for an employee
func (s *EmployeeService) GetCompetencies(nik string) ([]model.Competency, error) {
	return s.repo.GetCompetencies(nik)
}

// UpdateCompetencies updates competencies for an employee
func (s *EmployeeService) UpdateCompetencies(nik string, comps []model.Competency) error {
	if !internalpkg.IsValidNIK(nik) {
		return fmt.Errorf("NIK must contain digits only")
	}
	return s.repo.UpdateCompetencies(nik, comps)
}

// UpdatePhoto updates the photo URL for an employee
func (s *EmployeeService) UpdatePhoto(nik string, photoURL string) error {
	return s.repo.UpdatePhoto(nik, photoURL)
}

// GetEmployeesPaginated returns paginated employees with advanced filter support.
func (s *EmployeeService) GetEmployeesPaginated(f filter.Params, p pagination.Params) ([]model.Employee, int64, error) {
	return s.repo.ListPaginated(f, p)
}

// ImportEmployeesFromExcel reads an xlsx file and bulk-creates employees.
// Returns counts of imported, skipped records and any row-level errors.
func (s *EmployeeService) ImportEmployeesFromExcel(data []byte) (imported, skipped int, rowErrors []string, err error) {
	employees, parseErr := export.ParseEmployeeExcel(data)
	if parseErr != nil {
		return 0, 0, nil, fmt.Errorf("failed to parse excel: %w", parseErr)
	}

	// Departemen adalah daftar TERKONTROL (auth_form_options): baris dengan
	// departemen tak dikenal DITAHAN ke Pending Registrasi, bukan dibuat —
	// beda satu huruf saja sudah memecah filter dan opsi register. Posisi
	// lebih longgar: yang belum ada dibuat otomatis ke daftar opsi.
	deptSet := s.authOptionSet("department")
	posSet := s.authOptionSet("position")

	for _, emp := range employees {
		if !internalpkg.IsValidNIK(emp.NIK) {
			skipped++
			rowErrors = append(rowErrors, fmt.Sprintf("NIK %q: invalid (digits only)", emp.NIK))
			continue
		}
		if internalpkg.IsTrimmedEmpty(emp.Name) {
			skipped++
			rowErrors = append(rowErrors, fmt.Sprintf("NIK %q: name is required", emp.NIK))
			continue
		}

		existing, _ := s.repo.GetByNIK(emp.NIK)
		if existing != nil {
			skipped++
			rowErrors = append(rowErrors, fmt.Sprintf("NIK %q: already exists, skipped", emp.NIK))
			continue
		}

		e := emp // avoid loop-var capture
		e.Name = internalpkg.UpperTrim(e.Name)
		e.Dept = internalpkg.UpperTrim(e.Dept)
		e.Pos = internalpkg.UpperTrim(e.Pos)

		if s.settingsRepo != nil && !deptSet[e.Dept] {
			// termasuk departemen kosong — karyawan tanpa departemen tidak
			// bisa difilter di mana-mana
			_ = s.repo.UpsertPending(&model.PendingRegistration{
				NIK:    e.NIK,
				Name:   e.Name,
				Dept:   e.Dept,
				Pos:    e.Pos,
				Reason: "department not recognized",
			})
			skipped++
			rowErrors = append(rowErrors, fmt.Sprintf("NIK %q: department %q is not recognized — moved to Pending Registrasi", e.NIK, e.Dept))
			continue
		}
		if s.settingsRepo != nil && e.Pos != "" && !posSet[e.Pos] {
			// gagal (mis. kalah balapan unique) tidak menghalangi impor —
			// posisinya tinggal tidak tercatat sebagai opsi
			if cerr := s.settingsRepo.CreateAuthOption(&model.AuthFormOption{
				Kind:   "position",
				Name:   e.Pos,
				Active: true,
			}); cerr == nil {
				posSet[e.Pos] = true
			}
		}

		if createErr := s.repo.Create(&e); createErr != nil {
			skipped++
			rowErrors = append(rowErrors, fmt.Sprintf("NIK %q: %v", emp.NIK, createErr))
			continue
		}
		s.repo.DeletePendingByNIK(e.NIK)
		imported++
	}
	return imported, skipped, rowErrors, nil
}

// authOptionSet memuat daftar resmi Posisi/Departemen (auth_form_options)
// sebagai set nama KAPITAL. nil settingsRepo → set kosong.
func (s *EmployeeService) authOptionSet(kind string) map[string]bool {
	set := map[string]bool{}
	if s.settingsRepo == nil {
		return set
	}
	if opts, err := s.settingsRepo.GetAuthOptions(kind, false); err == nil {
		for _, o := range opts {
			set[internalpkg.UpperTrim(o.Name)] = true
		}
	}
	return set
}

// ResolvePendingRegistration: superadmin memperbaiki entri pending (salah
// ketik NIK/nama/departemen/posisi). Bila departemen barunya DIKENAL sistem,
// entri langsung diimpor menjadi karyawan (status "aktif"; posisi baru
// dibuat otomatis sebagai opsi) dan dihapus dari pending — resolved=true.
// Bila belum dikenal, entrinya hanya diperbarui dan tetap pending.
func (s *EmployeeService) ResolvePendingRegistration(id uint, nik, name, dept, pos string) (resolved bool, entry *model.PendingRegistration, err error) {
	row, gerr := s.repo.GetPendingByID(id)
	if gerr != nil || row == nil {
		return false, nil, fmt.Errorf("pending registration not found")
	}

	nik = strings.TrimSpace(nik)
	name = internalpkg.UpperTrim(name)
	dept = internalpkg.UpperTrim(dept)
	pos = internalpkg.UpperTrim(pos)
	if !internalpkg.IsValidNIK(nik) {
		return false, nil, fmt.Errorf("NIK must contain digits only")
	}
	if name == "" {
		return false, nil, fmt.Errorf("name is required")
	}
	if existing, _ := s.repo.GetByNIK(nik); existing != nil {
		return false, nil, fmt.Errorf("NIK is already registered as an employee")
	}

	if s.authOptionSet("department")[dept] {
		// Departemen kini resmi — impor. Posisi baru ikut dibuat otomatis,
		// aturan yang sama dengan impor Excel.
		if s.settingsRepo != nil && pos != "" && !s.authOptionSet("position")[pos] {
			_ = s.settingsRepo.CreateAuthOption(&model.AuthFormOption{
				Kind:   "position",
				Name:   pos,
				Active: true,
			})
		}
		emp := model.Employee{
			NIK:  nik,
			Name: name,
			Dept: dept,
			Pos:  pos,
			// Baris pending tidak membawa kolom status dari Excel asalnya —
			// default "aktif"; superadmin bisa mengubahnya di Data Karyawan.
			Status: "aktif",
		}
		if cerr := s.repo.Create(&emp); cerr != nil {
			return false, nil, fmt.Errorf("failed to create employee: %w", cerr)
		}
		_ = s.repo.DeletePending(row.ID)
		s.repo.DeletePendingByNIK(nik)
		return true, nil, nil
	}

	// Masih belum dikenal — simpan perbaikannya, tetap pending.
	row.NIK = nik
	row.Name = name
	row.Dept = dept
	row.Pos = pos
	if uerr := s.repo.UpdatePending(row); uerr != nil {
		if strings.Contains(uerr.Error(), "SQLSTATE 23505") ||
			strings.Contains(uerr.Error(), "UNIQUE constraint failed") {
			return false, nil, fmt.Errorf("NIK is already pending on another entry")
		}
		return false, nil, uerr
	}
	return false, row, nil
}

// ListPendingRegistrations mengembalikan baris impor yang ditahan
// (menu Karyawan → Pending Registrasi).
func (s *EmployeeService) ListPendingRegistrations() ([]model.PendingRegistration, error) {
	return s.repo.ListPending()
}

// DeletePendingRegistration menghapus satu entri pending — data karyawannya
// TIDAK dibuat; ini murni membersihkan daftar.
func (s *EmployeeService) DeletePendingRegistration(id uint) error {
	return s.repo.DeletePending(id)
}

// ExportEmployeesToExcel generates an xlsx for employees matching the given filter.
func (s *EmployeeService) ExportEmployeesToExcel(f filter.Params) ([]byte, error) {
	// ListPaginated caps at MaxPerPage per call — walk every page so the
	// export is complete once the data outgrows a single page.
	p := pagination.Params{Page: 1, PerPage: pagination.MaxPerPage}
	var all []model.Employee
	for {
		batch, total, err := s.repo.ListPaginated(f, p)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) == 0 || int64(len(all)) >= total {
			break
		}
		p.Page++
	}
	return export.GenerateEmployeeExcel(all)
}
