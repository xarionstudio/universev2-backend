package service

import (
	"fmt"
	"strings"
	"time"

	"universev/internal/dto"
	"universev/internal/export"
	"universev/internal/model"
	internalpkg "universev/internal/pkg"
)

/*
Impor Excel Master Data — Eq. Class dan Type EGI.

Dua langkah (Preview lalu Commit) dengan satu jalur validasi, sama seperti
impor karyawan; commit mem-parse dan memvalidasi ULANG berkasnya.

Kedua master ini kosakata yang dirujuk di mana-mana, jadi barisnya DIKUNCI
pada kolom yang benar-benar dirujuk:

  · Eq. Class → kolom `name` (kodenya, mis. "HD"). units_db.class_name,
    employee_competencies.eq_class, dan cascade di form Unit/Karyawan
    semuanya membaca nilai ini; `code` cuma penanda baris.
  · Type EGI  → kolom `name` (mis. "HD 785 / 777"). Inilah yang disimpan
    employee_competencies.class_name dan dicocokkan matcher alokasi
    otomatis (fleet_repo.typeiEgi).

Impor generik yang lama memakai repo.Create saja: entri yang sudah ada
gagal karena kode kembar lalu di-`continue` DIAM-DIAM, sehingga berkas
berisi seratus baris bisa melaporkan "0 imported" tanpa satu pun alasan.
Di sini baris yang sudah ada diperbarui, dan tiap kolom yang tertimpa
disebut satu per satu di preview.
*/

const maxMasterImportRows = 5000

type masterImportPlan struct {
	preview dto.MasterImportPreview
	writes  []masterPlannedWrite
}

type masterPlannedWrite struct {
	kind string // new | updated | unchanged
	// Kode baris yang sudah ada (kunci repo.Update); kosong untuk baris baru.
	code    string
	entry   interface{}
	updates map[string]interface{}
}

var masterCategoryLabels = map[string]string{
	"eqclass": "Eq. Class",
	"egi":     "Type EGI",
}

// PreviewMasterImport memvalidasi berkas tanpa menulis apa pun.
func (s *MasterService) PreviewMasterImport(category string, data []byte, fileName string) (*dto.MasterImportPreview, error) {
	plan, err := s.buildMasterPlan(category, data, fileName)
	if err != nil {
		return nil, err
	}
	return &plan.preview, nil
}

// CommitMasterImport memvalidasi ULANG lalu menulis. Berkas yang masih
// punya error ditolak utuh.
func (s *MasterService) CommitMasterImport(category string, data []byte, fileName string) (*dto.MasterImportResult, error) {
	plan, err := s.buildMasterPlan(category, data, fileName)
	if err != nil {
		return nil, err
	}
	if plan.preview.ErrorCount > 0 {
		return nil, fmt.Errorf("berkas masih memiliki %d baris bermasalah — perbaiki lalu unggah ulang", plan.preview.ErrorCount)
	}

	res := &dto.MasterImportResult{}
	for _, w := range plan.writes {
		switch w.kind {
		case "new":
			if err := s.repo.Create(category, w.entry); err != nil {
				return nil, fmt.Errorf("gagal menyimpan %q: %w", w.code, err)
			}
			res.Created++
		case "updated":
			if err := s.repo.Update(category, w.code, w.updates); err != nil {
				return nil, fmt.Errorf("gagal memperbarui %q: %w", w.code, err)
			}
			res.Updated++
		case "unchanged":
			res.Unchanged++
		}
	}
	return res, nil
}

// MasterImportTemplate menghasilkan template kosong untuk satu kategori.
func (s *MasterService) MasterImportTemplate(category string) ([]byte, error) {
	var eqClasses [][2]string
	if category == "egi" {
		for _, e := range s.eqClassEntries() {
			if e.Active {
				eqClasses = append(eqClasses, [2]string{
					internalpkg.UpperTrim(e.Name), strings.TrimSpace(e.Description),
				})
			}
		}
	}
	return export.GenerateMasterImportTemplate(category, eqClasses)
}

func (s *MasterService) eqClassEntries() []model.MasterEqClass {
	raw, err := s.repo.GetByCategory("eqclass")
	if err != nil {
		return nil
	}
	entries, _ := raw.([]model.MasterEqClass)
	return entries
}

// buildMasterPlan mem-parse dan memvalidasi berkas menjadi rencana tulis.
func (s *MasterService) buildMasterPlan(category string, data []byte, fileName string) (*masterImportPlan, error) {
	if !export.MasterImportCategories[category] {
		return nil, fmt.Errorf("kategori %q belum punya impor terpandu", category)
	}
	rows, err := export.ParseMasterImportFile(category, data)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("berkas tidak berisi baris data")
	}
	if len(rows) > maxMasterImportRows {
		return nil, fmt.Errorf("berkas melebihi %d baris — pecah menjadi beberapa berkas", maxMasterImportRows)
	}

	plan := &masterImportPlan{}
	pv := &plan.preview
	pv.FileName = fileName
	pv.Category = category
	pv.CategoryLabel = masterCategoryLabels[category]

	addErr := func(row int, key, val, issue string) {
		pv.Errors = append(pv.Errors, dto.ImportIssue{
			Row: fmt.Sprintf("%d", row), NIK: nikOrDash(key), Emp: val,
			Issue: issue, BadgeVariant: "danger", Badge: "Error",
		})
	}
	addWarn := func(row int, key, val, issue, badge string) {
		pv.Warnings = append(pv.Warnings, dto.ImportIssue{
			Row: fmt.Sprintf("%d", row), NIK: nikOrDash(key), Emp: val,
			Issue: issue, BadgeVariant: "warning", Badge: badge,
		})
	}

	// Baris yang sudah ada, diindeks dengan kunci yang dirujuk sistem
	// (name), plus himpunan `code` yang sudah terpakai supaya kode baru
	// tidak bentrok dengan baris lain.
	existing, usedCodes := s.masterIndex(category)
	// Kode Eq. Class yang sah — hanya dipakai kategori egi.
	eqSet := map[string]bool{}
	if category == "egi" {
		for _, e := range s.eqClassEntries() {
			eqSet[internalpkg.UpperTrim(e.Name)] = true
		}
	}

	seen := map[string]int{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if category == "eqclass" {
			// Kode Eq. Class dikunci KAPITAL: form karyawan dan form unit
			// membandingkannya setelah toUpperCase, jadi "hd" akan tampil
			// sebagai kelas yang tak pernah cocok.
			name = internalpkg.UpperTrim(name)
		}
		if name == "" {
			addErr(r.Row, "", "", fmt.Sprintf("Kolom %q wajib diisi", pv.CategoryLabel))
			continue
		}
		key := strings.ToUpper(name)
		if prev, dup := seen[key]; dup {
			addErr(r.Row, name, "", fmt.Sprintf("Kembar dengan baris %d di berkas yang sama", prev))
			continue
		}
		seen[key] = r.Row

		active, explicit := export.ParseActiveCell(r.Active)
		if r.Active != "" && !explicit {
			addErr(r.Row, name, r.Active,
				"Kolom Aktif tidak dikenali — isi Ya atau Tidak (boleh juga true/false, 1/0)")
			continue
		}

		extra := strings.TrimSpace(r.Extra)
		if category == "egi" {
			extra = internalpkg.UpperTrim(extra)
			// '' SAH: Type EGI boleh tak terklasifikasi (mis. SPARE) —
			// lihat migrasi 000031. Yang ditolak adalah kelas yang DIISI
			// tapi tidak ada: ia menghilangkan typenya dari cascade
			// Eq. Class → Type EGI di form Unit maupun form Karyawan.
			if extra != "" && !eqSet[extra] {
				issue := "Eq. Class tidak ada di master — impor master Eq. Class dulu, atau perbaiki ejaannya"
				if near := nearestKey(extra, eqSet); near != "" {
					issue += fmt.Sprintf(" (maksud Anda %q?)", near)
				}
				addErr(r.Row, name, extra, issue)
				continue
			}
			if extra == "" {
				addWarn(r.Row, name, "",
					"Tanpa Eq. Class — typenya tidak akan muncul di dropdown mana pun sampai kelasnya diisi",
					"Tanpa kelas")
			}
		}

		row := dto.MasterImportRow{
			Row:   r.Row,
			Name:  name,
			Extra: extra,
			Data:  joinNonEmpty(name, extra, activeLabel(active)),
		}

		prev, isUpdate := existing[key]
		if !isUpdate {
			row.Kind = "new"
			pv.NewCount++
			plan.writes = append(plan.writes, masterPlannedWrite{
				kind:  "new",
				code:  name,
				entry: newMasterEntry(category, freshCode(name, usedCodes), name, extra, active),
			})
			pv.Rows = append(pv.Rows, row)
			continue
		}

		row.Changes = diffMasterEntry(category, prev, name, extra, active)
		if len(row.Changes) == 0 {
			row.Kind = "unchanged"
			pv.UnchangedCount++
			plan.writes = append(plan.writes, masterPlannedWrite{kind: "unchanged", code: prev.Code})
		} else {
			row.Kind = "updated"
			pv.UpdatedCount++
			plan.writes = append(plan.writes, masterPlannedWrite{
				kind:    "updated",
				code:    prev.Code,
				updates: masterUpdates(category, name, extra, active),
			})
		}
		pv.Rows = append(pv.Rows, row)
	}

	pv.ErrorCount = len(pv.Errors)
	sortIssues(pv.Errors)
	sortIssues(pv.Warnings)
	return plan, nil
}

// masterEntryView — bentuk seragam satu baris master yang sudah tersimpan,
// supaya perbandingan dan diff tidak perlu tahu tipe per kategori.
type masterEntryView struct {
	Code   string
	Name   string
	Extra  string
	Active bool
}

func (s *MasterService) masterIndex(category string) (map[string]masterEntryView, map[string]bool) {
	index := map[string]masterEntryView{}
	codes := map[string]bool{}
	raw, err := s.repo.GetByCategory(category)
	if err != nil {
		return index, codes
	}
	switch entries := raw.(type) {
	case []model.MasterEqClass:
		for _, e := range entries {
			v := masterEntryView{Code: e.Code, Name: e.Name, Extra: e.Description, Active: e.Active}
			index[strings.ToUpper(strings.TrimSpace(e.Name))] = v
			codes[e.Code] = true
		}
	case []model.MasterEGIType:
		for _, e := range entries {
			v := masterEntryView{Code: e.Code, Name: e.Name, Extra: e.EqClass, Active: e.Active}
			index[strings.ToUpper(strings.TrimSpace(e.Name))] = v
			codes[e.Code] = true
		}
	}
	return index, codes
}

// freshCode: baris baru memakai namanya sebagai code, mengikuti konvensi
// seed (migrasi 000026 menulis code = name). Bila kode itu sudah dipegang
// baris lain, jatuh ke kode ber-stempel waktu seperti yang dilakukan form
// Tambah — code hanya penanda baris, jadi bentuknya tidak penting selama unik.
func freshCode(name string, used map[string]bool) string {
	if !used[name] {
		used[name] = true
		return name
	}
	code := fmt.Sprintf("%s-%d", name, time.Now().UnixNano())
	used[code] = true
	return code
}

func newMasterEntry(category, code, name, extra string, active bool) interface{} {
	switch category {
	case "eqclass":
		return &model.MasterEqClass{Code: code, Name: name, Description: extra, Active: active}
	case "egi":
		return &model.MasterEGIType{Code: code, Name: name, EqClass: extra, Active: active}
	}
	return nil
}

func masterUpdates(category, name, extra string, active bool) map[string]interface{} {
	switch category {
	case "eqclass":
		return map[string]interface{}{"name": name, "description": extra, "is_active": active}
	case "egi":
		return map[string]interface{}{"name": name, "eq_class": extra, "is_active": active}
	}
	return nil
}

func diffMasterEntry(category string, before masterEntryView, name, extra string, active bool) []dto.ImportChange {
	extraLabel := "Keterangan"
	if category == "egi" {
		extraLabel = "Eq. Class"
	}
	var out []dto.ImportChange
	// Nama dibandingkan apa adanya: perbedaan kapitalisasi PUN perubahan,
	// karena nilai inilah yang disalin ke units_db / kompetensi.
	if before.Name != name {
		out = append(out, dto.ImportChange{Field: "Nama", From: before.Name, To: name})
	}
	if strings.TrimSpace(before.Extra) != extra {
		out = append(out, dto.ImportChange{Field: extraLabel, From: before.Extra, To: extra})
	}
	if before.Active != active {
		out = append(out, dto.ImportChange{
			Field: "Aktif", From: activeLabel(before.Active), To: activeLabel(active),
		})
	}
	return out
}

func activeLabel(active bool) string {
	if active {
		return "Ya"
	}
	return "Tidak"
}

func joinNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " - ")
}

// nearestKey menebak ejaan yang dimaksud dari sehimpunan kunci — dipakai
// pesan error Eq. Class. Hanya untuk pesan; tidak pernah mengoreksi nilai.
func nearestKey(input string, set map[string]bool) string {
	keys := make(map[string]string, len(set))
	for k := range set {
		keys[k] = k
	}
	return nearestEGI(input, keys)
}
