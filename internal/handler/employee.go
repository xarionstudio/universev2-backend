package handler

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"universev/internal/dto"
	"universev/internal/middleware"
	"universev/internal/model"
	"universev/internal/repository"
	"universev/internal/service"
	"universev/pkg/filter"
	"universev/pkg/pagination"
	"universev/pkg/response"
)

type EmployeeHandler struct {
	empSvc    *service.EmployeeService
	uploadDir string
}

func NewEmployeeHandler(repo *repository.EmployeeRepo, settingsRepo *repository.SettingsRepo, masterRepo *repository.MasterRepo, uploadDir string) *EmployeeHandler {
	return &EmployeeHandler{
		empSvc:    service.NewEmployeeService(repo, settingsRepo, masterRepo),
		uploadDir: uploadDir,
	}
}

// Gerbang Riwayat Medis (med_history + med_monitor): modul RBAC `medical`.
// view sudah cukup untuk MELIHAT; menulis butuh manage. Semua route karyawan
// melewati RequirePermission("employees", ...), jadi peta permission-nya
// selalu tersedia di Locals.
func canSeeMedical(c fiber.Ctx) bool {
	lvl := middleware.PermsFromCtx(c)["medical"]
	return lvl == "view" || lvl == "manage"
}

func canEditMedical(c fiber.Ctx) bool {
	return middleware.PermsFromCtx(c)["medical"] == "manage"
}

// stripMedical mengosongkan riwayat medis SEBELUM serialisasi respons —
// penyembunyian di UI saja bukan penegakan; datanya tidak boleh keluar API.
func stripMedical(emps []model.Employee) {
	for i := range emps {
		emps[i].Medis = ""
		emps[i].MedMonitor = ""
	}
}

// GetEmployees godoc
// GET /api/employees
// Query params: page, perPage, search, status, dept, date_from, date_to, logic
func (h *EmployeeHandler) GetEmployees(c fiber.Ctx) error {
	f := filter.ParseFromCtx(c)
	p := pagination.Parse(c.Query("page"), c.Query("perPage"))

	employees, total, err := h.empSvc.GetEmployeesPaginated(f, p)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to fetch employees: "+err.Error())
	}
	if !canSeeMedical(c) {
		stripMedical(employees)
	}

	meta := pagination.BuildMeta(p, total)
	return response.SuccessPaged(c, fiber.StatusOK, "Success fetch employees", response.PagedData{
		Items:      employees,
		Pagination: meta,
	})
}

func (h *EmployeeHandler) GetEmployeeByNIK(c fiber.Ctx) error {
	nik := c.Params("nik")
	emp, err := h.empSvc.GetEmployeeByNIK(nik)
	if err != nil {
		msg := err.Error()
		if msg == "NIK must contain digits only" {
			return sendValidationError(c, "nik", msg)
		}
		return response.Error(c, fiber.StatusNotFound, "Employee not found")
	}
	if !canSeeMedical(c) {
		emp.Medis, emp.MedMonitor = "", ""
	}
	return response.Success(c, fiber.StatusOK, "Success fetch employee", emp)
}

func (h *EmployeeHandler) CreateEmployee(c fiber.Ctx) error {
	var req dto.CreateEmployeeRequest
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	newEmp, err := h.empSvc.CreateEmployee(req, canEditMedical(c))
	if err != nil {
		msg := err.Error()
		switch msg {
		case "NIK must contain digits only":
			return sendValidationError(c, "nik", msg)
		case "name is required":
			return sendValidationError(c, "name", "Name is required")
		case "invalid monitoring level: must be low, medium, or high":
			return sendValidationError(c, "medMonitor", msg)
		case "department is required", "department is not recognized":
			return sendValidationError(c, "dept", msg)
		case "position is required", "position is not recognized":
			return sendValidationError(c, "pos", msg)
		case "employee with this NIK already exists":
			return response.Error(c, fiber.StatusConflict, msg)
		default:
			return response.Error(c, fiber.StatusInternalServerError, msg)
		}
	}
	return response.Success(c, fiber.StatusCreated, "Employee created", newEmp)
}

func (h *EmployeeHandler) UpdateEmployee(c fiber.Ctx) error {
	nik := c.Params("nik")
	var req dto.UpdateEmployeeRequest
	if err := c.Bind().JSON(&req); err != nil {
		fmt.Printf("[DEBUG] UpdateEmployee bind error: %v | Raw body: %s\n", err, string(c.Body()))
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if err := h.empSvc.UpdateEmployee(nik, req, canEditMedical(c)); err != nil {
		msg := err.Error()
		switch msg {
		case "NIK must contain digits only":
			return sendValidationError(c, "nik", msg)
		case "name is required":
			return sendValidationError(c, "name", "Name is required")
		case "invalid monitoring level: must be low, medium, or high":
			return sendValidationError(c, "medMonitor", msg)
		case "department is required", "department is not recognized":
			return sendValidationError(c, "dept", msg)
		case "position is required", "position is not recognized":
			return sendValidationError(c, "pos", msg)
		case "employee not found":
			return response.Error(c, fiber.StatusNotFound, "Employee not found")
		default:
			return response.Error(c, fiber.StatusInternalServerError, msg)
		}
	}
	return response.Success(c, fiber.StatusOK, "Employee updated", nil)
}

func (h *EmployeeHandler) DeleteEmployee(c fiber.Ctx) error {
	nik := c.Params("nik")
	if err := h.empSvc.DeleteEmployee(nik); err != nil {
		msg := err.Error()
		if msg == "NIK must contain digits only" {
			return sendValidationError(c, "nik", msg)
		}
		return response.Error(c, fiber.StatusNotFound, "Employee not found")
	}
	return response.Success(c, fiber.StatusOK, "Employee deleted", nil)
}

func (h *EmployeeHandler) GetCompetencies(c fiber.Ctx) error {
	nik := c.Params("nik")
	comps, err := h.empSvc.GetCompetencies(nik)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to fetch competencies: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Success fetch competencies", comps)
}

func (h *EmployeeHandler) UpdateCompetencies(c fiber.Ctx) error {
	nik := c.Params("nik")

	// Support both shapes: { competencies: [...] } and direct array
	var body struct {
		Competencies []model.Competency `json:"competencies"`
	}
	if err := c.Bind().JSON(&body); err != nil {
		// Try direct array binding as fallback
		var comps []model.Competency
		if err2 := c.Bind().JSON(&comps); err2 != nil {
			return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
		}
		body.Competencies = comps
	}

	if err := h.empSvc.UpdateCompetencies(nik, body.Competencies); err != nil {
		msg := err.Error()
		if msg == "NIK must contain digits only" {
			return sendValidationError(c, "nik", msg)
		}
		return response.Error(c, fiber.StatusInternalServerError, "Failed to update competencies: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Competencies updated", nil)
}

func (h *EmployeeHandler) UploadPhoto(c fiber.Ctx) error {
	nik := c.Params("nik")
	if !isValidNIK(nik) {
		return sendValidationError(c, "nik", "NIK must contain digits only")
	}

	file, err := c.FormFile("photo")
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Photo file is required")
	}

	// Validate file type
	contentType := file.Header.Get("Content-Type")
	if contentType != "image/jpeg" && contentType != "image/png" {
		return response.Error(c, fiber.StatusBadRequest, "Only JPEG and PNG files are allowed")
	}

	// Validate file size (max 5MB)
	const maxFileSize = 5 << 20 // 5MB
	if file.Size > maxFileSize {
		return response.Error(c, fiber.StatusBadRequest, "File size exceeds maximum limit of 5MB")
	}

	// Sanitize filename to prevent path traversal
	safeFilename := strings.ReplaceAll(file.Filename, "..", "")
	safeFilename = strings.ReplaceAll(safeFilename, "/", "")
	safeFilename = strings.ReplaceAll(safeFilename, "\\", "")

	// Save to uploads directory
	photoDir := filepath.Join(h.uploadDir, "photos")
	if err := os.MkdirAll(photoDir, 0755); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to create upload directory: "+err.Error())
	}
	photoPath := filepath.Join(photoDir, nik+"_"+safeFilename)
	if err := c.SaveFile(file, photoPath); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to save photo: "+err.Error())
	}

	// Build a browser-accessible URL relative to the static /uploads mount
	relPath, err := filepath.Rel(h.uploadDir, photoPath)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to resolve photo path: "+err.Error())
	}
	photoURL := "/uploads/" + filepath.ToSlash(relPath)
	if err := h.empSvc.UpdatePhoto(nik, photoURL); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to update photo URL: "+err.Error())
	}

	return response.Success(c, fiber.StatusOK, "Photo uploaded successfully", fiber.Map{
		"photoUrl": photoURL,
	})
}

// readImportFile membaca berkas Excel dari field form `file`, dipakai
// bersama oleh preview dan commit supaya keduanya menolak berkas yang sama.
func readImportFile(c fiber.Ctx) ([]byte, string, error) {
	file, err := c.FormFile("file")
	if err != nil {
		return nil, "", fmt.Errorf("Excel file is required (field: 'file')")
	}
	fname := strings.ToLower(file.Filename)
	if !strings.HasSuffix(fname, ".xlsx") && !strings.HasSuffix(fname, ".xls") {
		return nil, "", fmt.Errorf("Only .xlsx or .xls files are accepted")
	}
	const maxSize = 10 << 20
	if file.Size > maxSize {
		return nil, "", fmt.Errorf("File size exceeds 10MB limit")
	}
	f, err := file.Open()
	if err != nil {
		return nil, "", fmt.Errorf("Failed to open uploaded file")
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, "", fmt.Errorf("Failed to read file")
	}
	return data, file.Filename, nil
}

// DownloadImportTemplate godoc
// GET /api/employees/import/template
//
// Template dibuat ulang tiap unduh agar sheet Referensi-nya (Type EGI per
// Eq. Class, Departemen, Posisi) selalu berisi master yang berlaku saat ini.
func (h *EmployeeHandler) DownloadImportTemplate(c fiber.Ctx) error {
	data, err := h.empSvc.EmployeeImportTemplate()
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to generate template: "+err.Error())
	}
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", `attachment; filename="template-karyawan-kompetensi.xlsx"`)
	// Template dibangkitkan ULANG tiap unduh karena isinya mengikuti master
	// (Type EGI, Departemen, Posisi) — URL-nya tetap sama sementara isinya
	// berubah, persis bentuk yang disajikan basi oleh cache browser.
	c.Set("Cache-Control", "no-store")
	return c.Send(data)
}

// PreviewImportEmployees godoc
// POST /api/employees/import/preview
// Content-Type: multipart/form-data — field: file (.xlsx)
//
// Tidak menulis apa pun: memulangkan rencana per baris (baru/diperbarui/
// tidak berubah/pending), daftar error yang memblokir, dan peringatan.
func (h *EmployeeHandler) PreviewImportEmployees(c fiber.Ctx) error {
	data, fname, err := readImportFile(c)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}
	preview, err := h.empSvc.PreviewEmployeeImport(data, fname)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Import preview ready", preview)
}

// ImportEmployees godoc
// POST /api/employees/import
// Content-Type: multipart/form-data — field: file (.xlsx)
//
// Berkasnya di-parse dan divalidasi ULANG di sini, bukan mengandalkan
// preview: berkas bisa berubah, dan master bisa bergeser di antara dua
// langkah. Berkas yang masih punya error ditolak utuh (422).
func (h *EmployeeHandler) ImportEmployees(c fiber.Ctx) error {
	data, fname, err := readImportFile(c)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}
	res, err := h.empSvc.CommitEmployeeImport(data, fname)
	if err != nil {
		return response.Error(c, fiber.StatusUnprocessableEntity, err.Error())
	}
	return response.Success(c, fiber.StatusOK, fmt.Sprintf(
		"Import selesai: %d baru, %d diperbarui, %d kompetensi",
		res.Created, res.Updated, res.KompUpdated), res)
}

// GetPendingRegistrations godoc
// GET /api/employees/pending — baris impor yang ditahan (departemen tak dikenal)
func (h *EmployeeHandler) GetPendingRegistrations(c fiber.Ctx) error {
	rows, err := h.empSvc.ListPendingRegistrations()
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to fetch pending registrations: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Success fetch pending registrations", rows)
}

// UpdatePendingRegistration godoc
// PUT /api/employees/pending/:id — perbaiki entri pending; bila departemen
// barunya dikenal sistem, entri langsung diimpor menjadi karyawan.
func (h *EmployeeHandler) UpdatePendingRegistration(c fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 32)
	if err != nil {
		return sendValidationError(c, "id", "Invalid pending registration ID")
	}

	var req struct {
		NIK  string `json:"nik"`
		Name string `json:"name"`
		Dept string `json:"dept"`
		Pos  string `json:"pos"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	resolved, entry, err := h.empSvc.ResolvePendingRegistration(uint(id), req.NIK, req.Name, req.Dept, req.Pos)
	if err != nil {
		msg := err.Error()
		switch msg {
		case "pending registration not found":
			return response.Error(c, fiber.StatusNotFound, "Pending registration not found")
		case "NIK must contain digits only":
			return sendValidationError(c, "nik", msg)
		case "name is required":
			return sendValidationError(c, "name", "Name is required")
		case "NIK is already registered as an employee":
			return response.Error(c, fiber.StatusConflict, msg)
		case "NIK is already pending on another entry":
			return response.Error(c, fiber.StatusConflict, msg)
		default:
			return response.Error(c, fiber.StatusInternalServerError, msg)
		}
	}

	msg := "Pending registration updated (still pending)"
	if resolved {
		msg = "Pending registration resolved — employee created"
	}
	return response.Success(c, fiber.StatusOK, msg, fiber.Map{
		"resolved": resolved,
		"entry":    entry,
	})
}

// DeletePendingRegistration godoc
// DELETE /api/employees/pending/:id
func (h *EmployeeHandler) DeletePendingRegistration(c fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 32)
	if err != nil {
		return sendValidationError(c, "id", "Invalid pending registration ID")
	}
	if err := h.empSvc.DeletePendingRegistration(uint(id)); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to delete pending registration: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Pending registration deleted", nil)
}

// ExportEmployees godoc
// GET /api/employees/export
// Accepts same filter params as GetEmployees; returns an xlsx download.
func (h *EmployeeHandler) ExportEmployees(c fiber.Ctx) error {
	f := filter.ParseFromCtx(c)

	xlsxData, err := h.empSvc.ExportEmployeesToExcel(f)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to generate export: "+err.Error())
	}

	fileName := fmt.Sprintf("employees_export_%s.xlsx", time.Now().Format("20060102"))
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	return c.Send(xlsxData)
}
