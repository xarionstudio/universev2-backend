package export

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"fmt"
	// excelize TIDAK meregistrasi decoder gambar sendiri — tanpa import ini
	// AddPictureFromBytes gagal "image: unknown format" dan logo kop hilang
	// diam-diam.
	_ "image/png"
	"io"
	"log"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"universev/internal/model"
)

// Logo UNGGUL untuk kop laporan/template — raster dari REPORT_LOGO_SVG
// frontend (lib/report/logo.ts), 1120×400 px, latar transparan.
//
//go:embed assets/logo_unggul.png
var logoUnggulPNG []byte

// ParseRosterExcel parses a roster Excel/CSV file and returns roster schedules
// Expected format: NIK | Nama | Dept | Posisi | 01..31 (shift codes D/N/OFF/etc)
func ParseRosterExcel(f io.Reader, month string) ([]model.RosterSchedule, error) {
	schedules, _, err := ParseRosterWithValidation(f, month, nil)
	return schedules, err
}

// ParseRosterWithValidation parses a roster Excel/CSV file, validates rows against rules and employee DB map, and returns schedules + validation result
func ParseRosterWithValidation(f io.Reader, month string, empMap map[string]string) ([]model.RosterSchedule, model.RosterValidationResult, error) {
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, model.RosterValidationResult{}, fmt.Errorf("failed to read roster file: %w", err)
	}

	excelFile, err := excelize.OpenReader(bytes.NewReader(data))
	if err == nil {
		defer excelFile.Close()
		return parseRosterExcelSheetWithValidation(excelFile, month, empMap)
	}

	return parseRosterCSVWithValidation(data, month, empMap)
}

func processRosterRows(rawRows [][]string, month string, empMap map[string]string, headerRows int) ([]model.RosterSchedule, model.RosterValidationResult) {
	var schedules []model.RosterSchedule
	var preview []model.RosterPreviewRow
	var errors []model.RosterError

	seenNIKs := make(map[string]int) // NIK -> first row index
	validCount := 0
	dupCount := 0
	errCount := 0

	// Parse days headers
	var days []string
	t, parseErr := time.Parse("2006-01", month)
	daysInMonth := 31
	monthName := "Jul"
	if parseErr == nil {
		daysInMonth = time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		monthName = t.Format("Jan")
	}

	for d := 1; d <= daysInMonth; d++ {
		days = append(days, fmt.Sprintf("%02d %s", d, monthName))
	}

	for i := headerRows; i < len(rawRows); i++ {
		row := rawRows[i]
		rowNum := i + 1
		if len(row) < 2 {
			continue
		}

		rawNIK := strings.TrimSpace(row[0])
		rawName := ""
		if len(row) > 1 {
			rawName = strings.TrimSpace(row[1])
		}

		if rawNIK == "" && rawName == "" {
			continue
		}

		rowHasError := false

		// Rule 1: Numeric NIK
		if !isNumeric(rawNIK) {
			rowHasError = true
			errors = append(errors, model.RosterError{
				Row:          fmt.Sprintf("%d", rowNum),
				NIK:          rawNIK,
				Emp:          rawName,
				Issue:        fmt.Sprintf("Format NIK bukan angka (\"%s\")", rawNIK),
				IssueEn:      fmt.Sprintf("NIK is not numeric (\"%s\")", rawNIK),
				BadgeVariant: "danger",
				Badge:        "Error",
			})
		}

		// Rule 2: Employee DB Check (if empMap is provided)
		empNameFromDB := ""
		if empMap != nil && rawNIK != "" {
			var exists bool
			empNameFromDB, exists = empMap[rawNIK]
			if !exists && isNumeric(rawNIK) {
				rowHasError = true
				errors = append(errors, model.RosterError{
					Row:          fmt.Sprintf("%d", rowNum),
					NIK:          rawNIK,
					Emp:          rawName,
					Issue:        "NIK tidak terdaftar di data karyawan",
					IssueEn:      "NIK not found in employee data",
					BadgeVariant: "danger",
					Badge:        "Error",
				})
			}
		}

		empName := rawName
		if empName == "" {
			empName = empNameFromDB
		}
		if empName == "" {
			empName = "—"
		}

		// Rule 3: Duplicate NIK
		if firstRow, exists := seenNIKs[rawNIK]; exists && rawNIK != "" {
			dupCount++
			errors = append(errors, model.RosterError{
				Row:          fmt.Sprintf("%d & %d", firstRow, rowNum),
				NIK:          rawNIK,
				Emp:          empName,
				Issue:        fmt.Sprintf("Baris ganda — baris %d yang dipakai", rowNum),
				IssueEn:      fmt.Sprintf("Duplicate rows — row %d is used", rowNum),
				BadgeVariant: "warning",
				Badge:        "Duplikat",
			})
		} else if rawNIK != "" {
			seenNIKs[rawNIK] = rowNum
		}

		// Parse Days Codes
		codesMap := make(map[int]string)
		consecutiveN := 0
		maxConsecutiveN := 0

		for dayIdx := 4; dayIdx < len(row) && dayIdx-3 <= daysInMonth; dayIdx++ {
			day := dayIdx - 3
			rawCode := strings.TrimSpace(row[dayIdx])

			if rawCode == "" {
				codesMap[day] = "—"
				rowHasError = true
				errors = append(errors, model.RosterError{
					Row:          fmt.Sprintf("%d", rowNum),
					NIK:          rawNIK,
					Emp:          empName,
					Issue:        fmt.Sprintf("Tanggal %d kosong — semua hari wajib berkode", day),
					IssueEn:      fmt.Sprintf("Day %d empty — every day must have a code", day),
					BadgeVariant: "danger",
					Badge:        "Error",
					Day:          day,
				})
				continue
			}

			normCode := normalizeShiftCode(rawCode)
			if normCode == "" {
				codesMap[day] = rawCode
				rowHasError = true
				errors = append(errors, model.RosterError{
					Row:          fmt.Sprintf("%d", rowNum),
					NIK:          rawNIK,
					Emp:          empName,
					Issue:        fmt.Sprintf("Kode \"%s\" pada %d %s — bukan kode roster yang dikenal", rawCode, day, monthName),
					IssueEn:      fmt.Sprintf("Code \"%s\" on %d %s — not a known roster code", rawCode, day, monthName),
					BadgeVariant: "danger",
					Badge:        "Error",
					Day:          day,
				})
				continue
			}

			codesMap[day] = normCode

			if normCode == "N" {
				consecutiveN++
				if consecutiveN > maxConsecutiveN {
					maxConsecutiveN = consecutiveN
				}
			} else {
				consecutiveN = 0
			}

			dateStr := fmt.Sprintf("%s-%02d", month, day)
			schedules = append(schedules, model.RosterSchedule{
				EmployeeNIK:  rawNIK,
				ScheduleDate: dateStr,
				ShiftCode:    normCode,
			})
		}

		// Rule 4: Consecutive Night shift rule (> 14 days)
		if maxConsecutiveN > 14 {
			rowHasError = true
			errors = append(errors, model.RosterError{
				Row:          fmt.Sprintf("%d", rowNum),
				NIK:          rawNIK,
				Emp:          empName,
				Issue:        fmt.Sprintf("N berurutan (%d hari) > 14 hari — melanggar aturan roster", maxConsecutiveN),
				IssueEn:      fmt.Sprintf("N consecutive (%d days) > 14 days — violates roster rules", maxConsecutiveN),
				BadgeVariant: "danger",
				Badge:        "Error",
			})
		}

		if rowHasError {
			errCount++
		} else {
			validCount++
		}

		preview = append(preview, model.RosterPreviewRow{
			NIK:   rawNIK,
			Name:  empName,
			Codes: codesMap,
		})
	}

	valResult := model.RosterValidationResult{
		Preview:    preview,
		Days:       days,
		Errors:     errors,
		ValidCount: validCount,
		DupCount:   dupCount,
		ErrCount:   errCount,
	}

	return schedules, valResult
}

func parseRosterExcelSheetWithValidation(f *excelize.File, month string, empMap map[string]string) ([]model.RosterSchedule, model.RosterValidationResult, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, model.RosterValidationResult{}, fmt.Errorf("no sheets found in roster file")
	}

	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, model.RosterValidationResult{}, fmt.Errorf("failed to read roster sheet: %w", err)
	}

	// Detect header row index
	headerRows := 3
	for idx, r := range rows {
		if len(r) > 0 && strings.EqualFold(strings.TrimSpace(r[0]), "NIK") {
			headerRows = idx + 1
			break
		}
	}

	schedules, validation := processRosterRows(rows, month, empMap, headerRows)
	return schedules, validation, nil
}

func parseRosterCSVWithValidation(data []byte, month string, empMap map[string]string) ([]model.RosterSchedule, model.RosterValidationResult, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	// Default csv mengunci jumlah field ke record PERTAMA — kop bermerek
	// (nilai hanya di E1-E3) membuat template yang di-save-as CSV oleh tool
	// pemangkas trailing-empty (Google Sheets dkk.) langsung ErrFieldCount
	// dan seluruh upload 400 tanpa preview. Baris ragged aman: downstream
	// (processRosterRows) sudah menjaga panjang tiap baris sendiri.
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, model.RosterValidationResult{}, fmt.Errorf("failed to parse CSV: %w", err)
	}

	headerRows := 1
	for idx, r := range rows {
		if len(r) > 0 && strings.EqualFold(strings.TrimSpace(r[0]), "NIK") {
			headerRows = idx + 1
			break
		}
	}

	schedules, validation := processRosterRows(rows, month, empMap, headerRows)
	return schedules, validation, nil
}

func normalizeShiftCode(code string) string {
	upper := strings.ToUpper(strings.TrimSpace(code))
	switch upper {
	// Shifts & attendance
	case "D", "N", "R", "STB", "OFF":
		return upper
	// Leave & permits
	case "CR", "AL", "LWP", "LWOP", "PH", "PHD":
		return upper
	// Sickness & absence
	case "S", "A":
		return upper
	// Medical & quarantine
	case "MCU", "MCR", "MCUF", "ISM", "OBC", "KRT":
		return upper
	// Assignment & training
	case "TGS", "DNS", "TRV", "TR", "TRS", "IN":
		return upper
	// Employment status
	case "TERM", "EOC", "RSG":
		return upper
	// Aliases
	case "C", "CT":
		return "CR"
	case "O", "OFFD", "OFFN":
		return "OFF"
	default:
		return ""
	}
}

func isNumeric(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0
}

// GenerateRosterExcel creates a real Excel file buffer containing Roster matrix data
// witaStamp: cap waktu gaya WITA, format yang sama dengan lib/report frontend
// ("01 Sep 2026 14:20 WITA"). Server berjalan UTC di container, jadi zonanya
// dipatok eksplisit UTC+8 — bukan time.Local.
func witaStamp() string {
	wita := time.FixedZone("WITA", 8*60*60)
	d := time.Now().In(wita)
	mon := [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
		"Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
	return fmt.Sprintf("%02d %s %d %02d:%02d WITA",
		d.Day(), mon[d.Month()-1], d.Year(), d.Hour(), d.Minute())
}

var monthNamesID = [...]string{"Januari", "Februari", "Maret", "April", "Mei",
	"Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

// addBrandHeader menggambar kop bermerek pada tiga baris pertama sheet:
// logo UNGGUL (embed, menutup ±kolom A-C) + judul, nama perusahaan, dan
// baris meta mulai kolom E. Data di bawahnya bebas — parser roster mencari
// baris ber-sel A "NIK", jadi kop tidak mengganggu impor.
func addBrandHeader(f *excelize.File, sheet, title, meta string) {
	scale := 0.15 // 1120×400 px → ±168×60 px, pas tiga baris 15pt
	// Kegagalan logo TIDAK menggagalkan unduhan (teks kop tetap ada), tapi
	// wajib berisik di log — temuan review 1 Sep: error yang ditelan senyap
	// menyembunyikan bug decoder PNG sampai tak ada logo sama sekali.
	if err := f.AddPictureFromBytes(sheet, "A1", &excelize.Picture{
		Extension: ".png",
		File:      logoUnggulPNG,
		Format:    &excelize.GraphicOptions{ScaleX: scale, ScaleY: scale},
	}); err != nil {
		log.Printf("[export] logo kop gagal ditanam di sheet %q: %v", sheet, err)
	}
	if styleTitle, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 13},
	}); err == nil {
		_ = f.SetCellStyle(sheet, "E1", "E1", styleTitle)
	}
	_ = f.SetCellValue(sheet, "E1", title)
	_ = f.SetCellValue(sheet, "E2", "PT Unggul Dinamika Utama")
	_ = f.SetCellValue(sheet, "E3", meta)
}

// GenerateRosterExcel membuat xlsx matriks roster. key "template" = template
// isian (kop "TEMPLATE ROSTER" + meta tanggal download); selainnya = laporan
// roster tersimpan. Kolom hari mengikuti JUMLAH HARI bulan terpilih — bukan
// selalu 31 (aturan user 29 Agu 2026).
func GenerateRosterExcel(key string, month string, dept string, rows []model.RosterExportRow) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	if month == "" {
		month = time.Now().Format("2006-01")
	}
	if dept == "" {
		dept = "All Department"
	}

	daysInMonth := 31
	monthLabel := month
	if t, err := time.Parse("2006-01", month); err == nil {
		daysInMonth = time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		monthLabel = fmt.Sprintf("%s %d", monthNamesID[t.Month()-1], t.Year())
	}

	sheetName := "Roster " + month
	index, err := f.NewSheet(sheetName)
	if err != nil {
		return nil, err
	}
	f.SetActiveSheet(index)
	_ = f.DeleteSheet("Sheet1")

	// Kop bermerek (permintaan user 1 Sep 2026: logo perusahaan + tanggal
	// download template | Universe)
	title := fmt.Sprintf("LAPORAN ROSTER %s — %s", dept, monthLabel)
	meta := fmt.Sprintf("Tanggal unduh: %s | UNIVERSE — Fleet Automation System", witaStamp())
	if key == "template" {
		title = fmt.Sprintf("TEMPLATE ROSTER %s — %s", dept, monthLabel)
		meta = fmt.Sprintf("Tanggal download template: %s | UNIVERSE — Fleet Automation System", witaStamp())
	}
	addBrandHeader(f, sheetName, title, meta)

	// Lebar kolom identitas + kolom hari yang ramping
	_ = f.SetColWidth(sheetName, "A", "A", 12)
	_ = f.SetColWidth(sheetName, "B", "B", 28)
	_ = f.SetColWidth(sheetName, "C", "C", 14)
	_ = f.SetColWidth(sheetName, "D", "D", 22)
	if lastDay, err := excelize.ColumnNumberToName(4 + daysInMonth); err == nil {
		_ = f.SetColWidth(sheetName, "E", lastDay, 4.5)
	}

	// Baris header data di baris 5 (baris 4 kosong sebagai pemisah kop) —
	// parser mendeteksinya lewat sel A "NIK", bukan posisi tetap.
	const headerRow = 5
	headers := []string{"NIK", "Nama Karyawan", "Departemen", "Posisi"}
	for i := 1; i <= daysInMonth; i++ {
		headers = append(headers, fmt.Sprintf("%02d", i))
	}
	if styleHead, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
	}); err == nil {
		if lastCell, cerr := excelize.CoordinatesToCellName(len(headers), headerRow); cerr == nil {
			_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", headerRow), lastCell, styleHead)
		}
	}
	for colIdx, header := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, headerRow)
		_ = f.SetCellValue(sheetName, cell, header)
	}

	// Real data rows from database
	for rowIdx, emp := range rows {
		r := rowIdx + headerRow + 1
		_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", r), emp.NIK)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("B%d", r), emp.Name)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("C%d", r), emp.Dept)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("D%d", r), emp.Pos)

		for day := 1; day <= daysInMonth; day++ {
			code := ""
			if emp.Schedules != nil {
				code = emp.Schedules[day]
			}
			cell, _ := excelize.CoordinatesToCellName(day+4, r)
			_ = f.SetCellValue(sheetName, cell, code)
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// ── Employee Excel ────────────────────────────────────────────────────────────

var employeeHeaders = []string{
	"NIK", "Nama", "Departemen", "Posisi", "Simper", "Status",
	"Perusahaan", "Jenis Alat", "No. HP", "BPJS", "Golongan Darah",
	"Mess", "Kamar", "Tgl Masuk", "Tgl Exp",
}

// GenerateEmployeeExcel creates an xlsx export of a slice of employees.
func GenerateEmployeeExcel(employees []model.Employee) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	sheet := "Employees"
	idx, err := f.NewSheet(sheet)
	if err != nil {
		return nil, err
	}
	f.SetActiveSheet(idx)
	_ = f.DeleteSheet("Sheet1")

	_ = f.SetCellValue(sheet, "A1", "DATA KARYAWAN - UniverseV2 System")
	_ = f.SetCellValue(sheet, "A2", fmt.Sprintf("Generated: %s", time.Now().Format("2006-01-02 15:04")))

	for colIdx, h := range employeeHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 4)
		_ = f.SetCellValue(sheet, cell, h)
	}

	for rowIdx, emp := range employees {
		r := rowIdx + 5
		vals := []interface{}{
			emp.NIK, emp.Name, emp.Dept, emp.Pos, emp.Simper, emp.Status,
			emp.Company, emp.Equip, emp.HP, emp.BPJS, emp.Blood,
			emp.Mess, emp.Kamar, emp.Join, emp.Exp,
		}
		for colIdx, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, r)
			_ = f.SetCellValue(sheet, cell, v)
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ParseEmployeeExcel reads an xlsx file and returns a slice of Employee models.
// Expected column order matches GenerateEmployeeExcel / employeeHeaders.
// Row 1-3 are treated as header/metadata rows and skipped; data starts at row 4
// or wherever the first row with a valid NIK value appears.
// WriteUnitDBExcel menghasilkan xlsx daftar unit (GET /api/units/db/export).
// Status diringkas satu kolom: breakdown > standby > ready > nonaktif —
// urutan prioritas yang sama dengan papan Status Unit.
func WriteUnitDBExcel(units []model.UnitDb) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "Units"
	idx, err := f.NewSheet(sheet)
	if err != nil {
		return nil, err
	}
	f.SetActiveSheet(idx)
	_ = f.DeleteSheet("Sheet1")

	headers := []string{"Code", "EGI", "Product", "Class", "Category", "Area", "Status", "Location", "Updated", "By"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	for r, u := range units {
		status := "nonaktif"
		switch {
		case u.Breakdown:
			status = "breakdown"
		case u.Standby:
			status = "standby"
		case u.Active:
			status = "ready"
		}
		vals := []string{u.Code, u.EGI, u.Product, u.Cls, u.Category, u.Area, status, u.Loc, u.Upd, u.By}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			_ = f.SetCellValue(sheet, cell, v)
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ParseEmployeeExcel(data []byte) ([]model.Employee, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot open excel: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("no sheets found in excel file")
	}
	sheet := sheets[0]

	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("cannot read rows: %w", err)
	}

	var employees []model.Employee
	// Skip rows until we find one where first cell looks like a NIK (non-empty, not a header word)
	dataStarted := false
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		first := strings.TrimSpace(row[0])
		// Detect header rows by checking if first cell is a known header keyword
		if !dataStarted {
			if strings.EqualFold(first, "NIK") {
				dataStarted = true
			}
			continue
		}
		if first == "" {
			continue
		}

		emp := model.Employee{}
		if len(row) > 0 {
			emp.NIK = strings.TrimSpace(row[0])
		}
		if len(row) > 1 {
			emp.Name = strings.TrimSpace(row[1])
		}
		if len(row) > 2 {
			emp.Dept = strings.TrimSpace(row[2])
		}
		if len(row) > 3 {
			emp.Pos = strings.TrimSpace(row[3])
		}
		if len(row) > 4 {
			emp.Simper = strings.TrimSpace(row[4])
		}
		if len(row) > 5 {
			emp.Status = strings.TrimSpace(row[5])
		}
		if len(row) > 6 {
			emp.Company = strings.TrimSpace(row[6])
		}
		if len(row) > 7 {
			emp.Equip = strings.TrimSpace(row[7])
		}
		if len(row) > 8 {
			emp.HP = strings.TrimSpace(row[8])
		}
		if len(row) > 9 {
			emp.BPJS = strings.TrimSpace(row[9])
		}
		if len(row) > 10 {
			emp.Blood = strings.TrimSpace(row[10])
		}
		if len(row) > 11 {
			emp.Mess = strings.TrimSpace(row[11])
		}
		if len(row) > 12 {
			emp.Kamar = strings.TrimSpace(row[12])
		}
		if len(row) > 13 {
			emp.Join = strings.TrimSpace(row[13])
		}
		if len(row) > 14 {
			emp.Exp = strings.TrimSpace(row[14])
		}
		employees = append(employees, emp)
	}
	return employees, nil
}

// ── MasterExcelEntry represents a generic excel import/export row ──
type MasterExcelEntry struct {
	ID     string
	Name   string
	A      string
	B      string
	Active bool
}

// ── Master Data Excel ─────────────────────────────────────────────────────────

var masterHeaders = []string{"ID", "Name", "Field A", "Field B", "Active"}

// GenerateMasterExcel creates an xlsx export of master data entries.
// entries is a slice of per-category structs (e.g. []model.MasterEGIType).
func GenerateMasterExcel(category string, raw interface{}) ([]byte, error) {
	entries := masterEntriesToExcel(raw)
	f := excelize.NewFile()
	defer f.Close()

	sheet := "Master - " + category
	idx, err := f.NewSheet(sheet)
	if err != nil {
		return nil, err
	}
	f.SetActiveSheet(idx)
	_ = f.DeleteSheet("Sheet1")

	_ = f.SetCellValue(sheet, "A1", fmt.Sprintf("MASTER DATA: %s - UniverseV2 System", strings.ToUpper(category)))
	_ = f.SetCellValue(sheet, "A2", fmt.Sprintf("Generated: %s", time.Now().Format("2006-01-02 15:04")))

	for colIdx, h := range masterHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 4)
		_ = f.SetCellValue(sheet, cell, h)
	}

	for rowIdx, entry := range entries {
		r := rowIdx + 5
		active := "false"
		if entry.Active {
			active = "true"
		}
		vals := []interface{}{entry.ID, entry.Name, entry.A, entry.B, active}
		for colIdx, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, r)
			_ = f.SetCellValue(sheet, cell, v)
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// masterEntriesToExcel converts a per-category slice to []MasterExcelEntry for export
func masterEntriesToExcel(raw interface{}) []MasterExcelEntry {
	switch v := raw.(type) {
	case []model.MasterEGIType:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.EqClass, Active: e.Active}
		}
		return out
	case []model.MasterProduct:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, Active: e.Active}
		}
		return out
	case []model.MasterEqClass:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.Description, Active: e.Active}
		}
		return out
	case []model.MasterArea:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.Category, Active: e.Active}
		}
		return out
	case []model.MasterTempudo:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.Location, B: e.PickupType, Active: e.Active}
		}
		return out
	case []model.MasterBus:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.EGIType, B: e.DepartureTime, Active: e.Active}
		}
		return out
	case []model.MasterLocationEx:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.BusCode, B: e.TempudoCode, Active: e.Active}
		}
		return out
	case []model.MasterMess:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.Block, Active: e.Active}
		}
		return out
	case []model.MasterRunningText:
		out := make([]MasterExcelEntry, len(v))
		for i, e := range v {
			out[i] = MasterExcelEntry{ID: e.Code, Name: e.Name, A: e.TargetDisplay, B: e.TextColor, Active: e.Active}
		}
		return out
	}
	return nil
}

// ParseMasterExcel reads an xlsx file and returns a slice of MasterExcelEntry.
// Column order: ID | Name | Field A | Field B | Active
func ParseMasterExcel(data []byte) ([]MasterExcelEntry, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot open excel: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("no sheets found in excel file")
	}
	sheet := sheets[0]

	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("cannot read rows: %w", err)
	}

	var entries []MasterExcelEntry
	dataStarted := false
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		first := strings.TrimSpace(row[0])
		if !dataStarted {
			if strings.EqualFold(first, "ID") || strings.EqualFold(first, "Name") {
				dataStarted = true
			}
			continue
		}

		// Name (col 1) is required; ID is optional (will be generated on save)
		name := ""
		if len(row) > 1 {
			name = strings.TrimSpace(row[1])
		}
		if name == "" {
			continue
		}

		entry := MasterExcelEntry{}
		if len(row) > 0 {
			entry.ID = strings.TrimSpace(row[0])
		}
		entry.Name = name
		if len(row) > 2 {
			entry.A = strings.TrimSpace(row[2])
		}
		if len(row) > 3 {
			entry.B = strings.TrimSpace(row[3])
		}
		if len(row) > 4 {
			entry.Active = strings.EqualFold(strings.TrimSpace(row[4]), "true")
		} else {
			entry.Active = true // default active
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// ── FTW Excel ─────────────────────────────────────────────────────────────────

var ftwHeaders = []string{
	"Tanggal", "NIK", "Nama", "Departemen", "Shift",
	"Tidur (menit)", "Status", "Bisa Kerja", "Jam Istirahat",
}

// GenerateFTWExcel creates an xlsx export of FTW log records.
func GenerateFTWExcel(records []model.FTWRecord) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	sheet := "FTW Logs"
	idx, err := f.NewSheet(sheet)
	if err != nil {
		return nil, err
	}
	f.SetActiveSheet(idx)
	_ = f.DeleteSheet("Sheet1")

	_ = f.SetCellValue(sheet, "A1", "LAPORAN FIT TO WORK - UniverseV2 System")
	_ = f.SetCellValue(sheet, "A2", fmt.Sprintf("Generated: %s", time.Now().Format("2006-01-02 15:04")))

	for colIdx, h := range ftwHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 4)
		_ = f.SetCellValue(sheet, cell, h)
	}

	for rowIdx, rec := range records {
		r := rowIdx + 5
		canWork := "Tidak"
		if rec.CanWork {
			canWork = "Ya"
		}
		sleepMin := 0
		if rec.SleepMin != nil {
			sleepMin = *rec.SleepMin
		}
		vals := []interface{}{
			string(rec.Date), rec.NIK, rec.Name, rec.Dept, rec.Shift,
			sleepMin, string(rec.St), canWork, rec.RestHours,
		}
		for colIdx, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, r)
			_ = f.SetCellValue(sheet, cell, v)
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ── Unit DB Excel ────────────────────────────────────────────────────────────

// ParseUnitDBExcel reads an xlsx file and returns a slice of UnitDb models.
// Columns: Code | Class | EGI | Product | Work Area | Location | Category (opsional)
func ParseUnitDBExcel(data []byte) ([]model.UnitDb, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot open excel file: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("no sheets found in excel file")
	}
	sheet := sheets[0]

	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("cannot read rows: %w", err)
	}

	var units []model.UnitDb
	dataStarted := false

	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		first := strings.TrimSpace(row[0])
		if !dataStarted {
			if strings.EqualFold(first, "code") || strings.EqualFold(first, "kode unit") || strings.EqualFold(first, "unit code") {
				dataStarted = true
			}
			continue
		}
		if first == "" {
			continue
		}

		unit := model.UnitDb{
			Code:   first,
			Active: true,
			Upd:    time.Now().Format("2006-01-02"),
			By:     "System Import",
		}

		if len(row) > 1 {
			unit.Cls = strings.TrimSpace(row[1])
		}
		if len(row) > 2 {
			unit.EGI = strings.TrimSpace(row[2])
		}
		if len(row) > 3 {
			unit.Product = strings.TrimSpace(row[3])
		}
		if len(row) > 4 {
			unit.Area = strings.TrimSpace(row[4])
		}
		if len(row) > 5 {
			unit.Loc = strings.TrimSpace(row[5])
		}
		if len(row) > 6 {
			unit.Category = strings.TrimSpace(row[6])
		}

		units = append(units, unit)
	}

	return units, nil
}

// ── User Excel ───────────────────────────────────────────────────────────────

type UserImportRow struct {
	Name  string
	Email string
	NIK   string
	Role  string
}

// ParseUserExcel reads an xlsx file and returns user import rows.
// Columns: Name | Email | NIK | Role
func ParseUserExcel(data []byte) ([]UserImportRow, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot open excel file: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("no sheets found in excel file")
	}
	sheet := sheets[0]

	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("cannot read rows: %w", err)
	}

	var userRows []UserImportRow
	dataStarted := false

	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		first := strings.TrimSpace(row[0])
		if !dataStarted {
			if strings.EqualFold(first, "name") || strings.EqualFold(first, "nama") {
				dataStarted = true
			}
			continue
		}
		if first == "" {
			continue
		}

		uRow := UserImportRow{Name: first}
		if len(row) > 1 {
			uRow.Email = strings.TrimSpace(row[1])
		}
		if len(row) > 2 {
			uRow.NIK = strings.TrimSpace(row[2])
		}
		if len(row) > 3 {
			uRow.Role = strings.TrimSpace(row[3])
		}

		// NIK kini identitas akun. SEMUA baris bernama diikutkan — termasuk
		// yang NIK dan emailnya kosong — supaya service yang memutuskan dan
		// MELAPORKAN baris tidak valid; membuangnya di sini membuat admin
		// mengira semua karyawan di berkas berhasil dibuat.
		userRows = append(userRows, uRow)
	}

	return userRows, nil
}
