package handler

import (
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"universev/internal/export"
	"universev/internal/model"
	"universev/internal/service"
	"universev/pkg/response"
)

// paramCode — kode entri dari segmen path ":id". Kode master boleh berisi
// spasi ("Mess 31 Blok A"), jadi klien mengirimnya ter-escape; unescape di
// sini aman dua arah (string tanpa '%' lolos apa adanya).
func paramCode(c fiber.Ctx) string {
	code := c.Params("id")
	if dec, err := url.PathUnescape(code); err == nil {
		return dec
	}
	return code
}

type MasterHandler struct {
	masterSvc *service.MasterService
}

func NewMasterHandler(masterSvc *service.MasterService) *MasterHandler {
	return &MasterHandler{masterSvc: masterSvc}
}

func (h *MasterHandler) GetMasterByCategory(c fiber.Ctx) error {
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}

	page, perPage := service.ParsePaginationParams(
		c.Query("page"),
		c.Query("perPage"),
	)
	search := c.Query("search")

	result, err := h.masterSvc.GetMasterByCategory(cat, page, perPage, search)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to fetch master entries: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Success fetch master data", result)
}

func (h *MasterHandler) CreateMasterEntry(c fiber.Ctx) error {
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}

	// Parse raw JSON into map
	var body map[string]interface{}
	if err := c.Bind().JSON(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	name, _ := body["name"].(string)
	if isTrimmedEmpty(name) {
		return sendValidationError(c, "name", "Name is required")
	}

	// Build per-category struct from generic map
	entry := buildEntryFromMap(cat, body)
	if entry == nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid category")
	}

	created, err := h.masterSvc.BulkCreate(cat, []interface{}{entry})
	if err != nil {
		if isDuplicateKeyErr(err) {
			return response.Error(c, fiber.StatusConflict, "Code already exists in this category")
		}
		return response.Error(c, fiber.StatusInternalServerError, "Failed to create master entry: "+err.Error())
	}
	createdEntries, ok := created.([]interface{})
	if !ok || len(createdEntries) != 1 {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to build created master entry")
	}
	return response.Success(c, fiber.StatusCreated, "Master entry created", createdEntries[0])
}

func (h *MasterHandler) UpdateMasterEntry(c fiber.Ctx) error {
	code := paramCode(c)
	if isTrimmedEmpty(code) {
		return response.Error(c, fiber.StatusBadRequest, "Entry code is required")
	}
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}

	var body map[string]interface{}
	if err := c.Bind().JSON(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	// Build updates map with only the fields that were sent
	updates := buildUpdatesMap(cat, body)
	if len(updates) == 0 {
		return response.Error(c, fiber.StatusBadRequest, "No valid fields to update")
	}

	if err := h.masterSvc.UpdateEntry(cat, code, updates); err != nil {
		switch err.Error() {
		case "invalid category":
			return response.Error(c, fiber.StatusBadRequest, "Invalid category")
		case "entry not found":
			return response.Error(c, fiber.StatusNotFound, "Master entry not found")
		}
		if isDuplicateKeyErr(err) {
			return response.Error(c, fiber.StatusConflict, "Code already exists in this category")
		}
		return response.Error(c, fiber.StatusInternalServerError, "Failed to update master entry: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Master entry updated", nil)
}

func (h *MasterHandler) DeleteMasterEntry(c fiber.Ctx) error {
	code := paramCode(c)
	if isTrimmedEmpty(code) {
		return response.Error(c, fiber.StatusBadRequest, "Entry code is required")
	}
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}

	if err := h.masterSvc.BulkDelete(cat, []string{code}); err != nil {
		switch err.Error() {
		case "invalid category":
			return response.Error(c, fiber.StatusBadRequest, "Invalid category")
		case "entry not found":
			return response.Error(c, fiber.StatusNotFound, "Master entry not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "Failed to delete master entry: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Master entry deleted", nil)
}

// readMasterImportFile membaca berkas Excel dari field form `file`,
// dipakai bersama preview dan commit supaya keduanya menolak berkas yang sama.
func readMasterImportFile(c fiber.Ctx) ([]byte, string, error) {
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

// DownloadMasterImportTemplate godoc
// GET /api/master/:category/import/template
//
// Hanya untuk kategori yang punya impor terpandu (Eq. Class, Type EGI).
// Template Type EGI membawa sheet Referensi berisi kode Eq. Class yang
// berlaku saat ini, jadi dibangkitkan ulang tiap unduh.
func (h *MasterHandler) DownloadMasterImportTemplate(c fiber.Ctx) error {
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}
	data, err := h.masterSvc.MasterImportTemplate(cat)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="template-master-%s.xlsx"`, cat))
	// Isinya mengikuti master (daftar Eq. Class), sementara URL-nya tetap —
	// persis bentuk yang disajikan basi oleh cache browser.
	c.Set("Cache-Control", "no-store")
	return c.Send(data)
}

// PreviewImportMaster godoc
// POST /api/master/:category/import/preview
//
// Tidak menulis apa pun: memulangkan rencana per baris (baru/diperbarui/
// tidak berubah), error yang memblokir, dan peringatan.
func (h *MasterHandler) PreviewImportMaster(c fiber.Ctx) error {
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}
	data, fname, err := readMasterImportFile(c)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}
	preview, err := h.masterSvc.PreviewMasterImport(cat, data, fname)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Import preview ready", preview)
}

// ImportMaster godoc
// POST /api/master/:category/import
// Content-Type: multipart/form-data — field: file (.xlsx)
//
// Kategori dengan impor terpandu (Eq. Class, Type EGI) mem-parse dan
// memvalidasi ULANG berkasnya di sini, bukan memercayai preview, dan
// menolak berkas bercacat seluruhnya (422). Kategori lain masih memakai
// jalur generik lama.
func (h *MasterHandler) ImportMaster(c fiber.Ctx) error {
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}

	data, fname, err := readMasterImportFile(c)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, err.Error())
	}

	if export.MasterImportCategories[cat] {
		res, cerr := h.masterSvc.CommitMasterImport(cat, data, fname)
		if cerr != nil {
			return response.Error(c, fiber.StatusUnprocessableEntity, cerr.Error())
		}
		return response.Success(c, fiber.StatusOK, fmt.Sprintf(
			"Import selesai: %d baru, %d diperbarui", res.Created, res.Updated), res)
	}

	imported, err := h.masterSvc.ImportFromExcel(cat, data)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Import failed: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK,
		fmt.Sprintf("Import completed: %d entries imported into category '%s'", imported, cat),
		fiber.Map{"imported": imported, "category": cat},
	)
}

// ExportMaster godoc
// GET /api/master/:category/export
// Returns an xlsx file download of all entries in the given category.
func (h *MasterHandler) ExportMaster(c fiber.Ctx) error {
	cat := c.Params("category")
	if isTrimmedEmpty(cat) {
		return response.Error(c, fiber.StatusBadRequest, "Category parameter is required")
	}

	xlsxData, err := h.masterSvc.ExportToExcel(cat)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to generate export: "+err.Error())
	}

	fileName := fmt.Sprintf("master_%s_%s.xlsx", cat, time.Now().Format("20060102"))
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	return c.Send(xlsxData)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// isDuplicateKeyErr — pelanggaran unik code (Postgres 23505 / SQLite) →
// biarkan handler menjawab 409, bukan 500 dengan pesan mentah driver.
func isDuplicateKeyErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "UNIQUE constraint")
}

func buildEntryFromMap(cat string, body map[string]interface{}) interface{} {
	name, _ := body["name"].(string)
	active := true
	if v, ok := body["active"].(bool); ok {
		active = v
	}

	// Generate a code if not provided (DB requires code UNIQUE NOT NULL)
	genCode := func(prefix string) string {
		if c, ok := body["code"].(string); ok && c != "" {
			return c
		}
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}

	switch cat {
	case "egi":
		eqClass, _ := body["eqClass"].(string)
		return &model.MasterEGIType{Code: genCode("egi"), Name: name, EqClass: eqClass, Active: active}
	case "product":
		return &model.MasterProduct{Code: genCode("prod"), Name: name, Active: active}
	case "eqclass":
		desc, _ := body["description"].(string)
		return &model.MasterEqClass{Code: genCode("eq"), Name: name, Description: desc, Active: active}
	case "area":
		category, _ := body["category"].(string)
		return &model.MasterArea{Code: genCode("area"), Name: name, Category: category, Active: active}
	case "tempudo":
		loc, _ := body["location"].(string)
		pickup, _ := body["pickupType"].(string)
		return &model.MasterTempudo{Code: genCode("tp"), Name: name, Location: loc, PickupType: pickup, Active: active}
	case "bus":
		egiType, _ := body["egiType"].(string)
		depTime, _ := body["departureTime"].(string)
		return &model.MasterBus{Code: genCode("bus"), Name: name, EGIType: egiType, DepartureTime: depTime, Active: active}
	case "lokasiex":
		busCode, _ := body["busCode"].(string)
		tempudoCode, _ := body["tempudoCode"].(string)
		return &model.MasterLocationEx{Code: genCode("lex"), Name: name, BusCode: busCode, TempudoCode: tempudoCode, Active: active}
	case "mess":
		block, _ := body["block"].(string)
		return &model.MasterMess{Code: genCode("mess"), Name: name, Block: block, Active: active}
	case "runtext":
		target, _ := body["targetDisplay"].(string)
		color, _ := body["textColor"].(string)
		return &model.MasterRunningText{Code: genCode("rt"), Name: name, TargetDisplay: target, TextColor: color, Active: active}
	}
	return nil
}

func buildUpdatesMap(cat string, body map[string]interface{}) map[string]interface{} {
	updates := make(map[string]interface{})

	if v, ok := body["name"].(string); ok {
		updates["name"] = v
	}
	if v, ok := body["active"].(bool); ok {
		updates["is_active"] = v
	}

	switch cat {
	case "egi":
		if v, ok := body["code"].(string); ok {
			updates["code"] = v
		}
		if v, ok := body["eqClass"].(string); ok {
			updates["eq_class"] = v
		}
	case "product":
		if v, ok := body["code"].(string); ok {
			updates["code"] = v
		}
	case "eqclass":
		if v, ok := body["description"].(string); ok {
			updates["description"] = v
		}
	case "area":
		if v, ok := body["category"].(string); ok {
			updates["category"] = v
		}
	case "tempudo":
		if v, ok := body["location"].(string); ok {
			updates["location"] = v
		}
		if v, ok := body["pickupType"].(string); ok {
			updates["pickup_type"] = v
		}
	case "bus":
		if v, ok := body["egiType"].(string); ok {
			updates["egi_type"] = v
		}
		if v, ok := body["departureTime"].(string); ok {
			updates["departure_time"] = v
		}
	case "lokasiex":
		if v, ok := body["busCode"].(string); ok {
			updates["bus_code"] = v
		}
		if v, ok := body["tempudoCode"].(string); ok {
			updates["tempudo_code"] = v
		}
	case "mess":
		if v, ok := body["block"].(string); ok {
			updates["block"] = v
		}
	case "runtext":
		if v, ok := body["targetDisplay"].(string); ok {
			updates["target_display"] = v
		}
		if v, ok := body["textColor"].(string); ok {
			updates["text_color"] = v
		}
	}

	return updates
}
