package repository

import (
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"universev/internal/model"
)

type FleetRepo struct {
	db *gorm.DB
}

func NewFleetRepo(db *gorm.DB) *FleetRepo {
	return &FleetRepo{db: db}
}

func (r *FleetRepo) GetUnitStatuses() ([]model.Unit, error) {
	var rows []model.UnitStatusRow
	if err := r.db.Order("unit_code ASC").Find(&rows).Error; err != nil {
		return nil, err
	}

	// Riwayat diambil SEKALI dengan window function (Postgres & SQLite modern):
	// papan kini ~514 unit hasil backfill 000024 dan dipoll 60 detik oleh
	// beberapa halaman — versi per-baris berarti 1+N query per panggilan.
	var histRows []model.UnitHistoryRow
	if err := r.db.Raw(`SELECT id, unit_code, hist_when, hist_what, hist_why, hist_status FROM (
			SELECT h.*, ROW_NUMBER() OVER (PARTITION BY unit_code ORDER BY id DESC) AS rn
			FROM unit_status_histories h
		) t WHERE rn <= 10 ORDER BY unit_code ASC, id DESC`).Scan(&histRows).Error; err != nil {
		return nil, err
	}
	histBy := make(map[string][]model.UnitHist, len(rows))
	for _, h := range histRows {
		histBy[h.UnitCode] = append(histBy[h.UnitCode], model.UnitHist{h.HistWhen, h.HistWhat, h.HistWhy, h.HistStatus})
	}

	units := make([]model.Unit, 0, len(rows))
	for _, row := range rows {
		units = append(units, model.Unit{
			Code:   row.Code,
			Type:   row.TypeInfo,
			Status: row.Status,
			Loc:    row.Location,
			Upd:    row.UpdatedNote,
			Hist:   histBy[row.Code],
		})
	}

	return units, nil
}

func (r *FleetRepo) GetUnitHistory(code string) ([]model.UnitHist, error) {
	var rows []model.UnitHistoryRow
	err := r.db.Where("unit_code = ?", code).Order("id DESC").Limit(20).Find(&rows).Error
	if err != nil {
		return nil, err
	}

	var hist []model.UnitHist
	for _, h := range rows {
		hist = append(hist, model.UnitHist{h.HistWhen, h.HistWhat, h.HistWhy, h.HistStatus})
	}
	return hist, nil
}

func (r *FleetRepo) UpdateUnitStatus(code string, status model.UnitStatus, note string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.UnitStatusRow{}).Where("unit_code = ?", code).
			Updates(map[string]interface{}{"status": string(status), "updated_note": note}).Error; err != nil {
			return err
		}
		return tx.Model(&model.UnitDb{}).Where("code = ?", code).Updates(map[string]interface{}{
			"is_breakdown": status == model.UnitStatusBreakdown,
			"is_standby":   status == model.UnitStatusStandby,
		}).Error
	})
}

func (r *FleetRepo) AddUnitHistory(code, when, what, why, status string) error {
	return r.db.Create(&model.UnitHistoryRow{
		UnitCode: code, HistWhen: when, HistWhat: what, HistWhy: why, HistStatus: status,
	}).Error
}

func (r *FleetRepo) GetFleetSettings() ([]model.FleetSetting, error) {
	var fleets []model.FleetSetting
	if err := r.db.Order("id ASC").Find(&fleets).Error; err != nil {
		return nil, err
	}

	for i, f := range fleets {
		var fsu []model.FleetSettingUnit
		// urutan deterministik: kolom posisi tidak ada, jadi urutan klik saat
		// menyimpan memang tak terpulihkan — tanpa ORDER BY urutan badge di UI
		// bisa berubah antar kunjungan mengikuti heap/index scan
		r.db.Where("fleet_setting_id = ?", f.ID).Order("unit_code ASC").Find(&fsu)
		var codes []string
		for _, u := range fsu {
			codes = append(codes, u.UnitCode)
		}
		fleets[i].Units = codes
	}

	return fleets, nil
}

func (r *FleetRepo) CreateFleetSetting(f *model.FleetSetting) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(f).Error; err != nil {
			return err
		}
		for _, code := range f.Units {
			if err := tx.Create(&model.FleetSettingUnit{FleetSettingID: f.ID, UnitCode: code}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *FleetRepo) UpdateFleetSetting(id uint, f *model.FleetSetting) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.FleetSetting{}).Where("id = ?", id).Updates(map[string]interface{}{
			"digger_code": f.Digger,
			"location":    f.Loc,
			"bus_code":    f.Bus,
			"is_active":   f.Active,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("fleet_setting_id = ?", id).Delete(&model.FleetSettingUnit{}).Error; err != nil {
			return err
		}
		for _, code := range f.Units {
			if err := tx.Create(&model.FleetSettingUnit{FleetSettingID: id, UnitCode: code}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// FleetDiggerTaken — apakah digger_code sudah dipakai fleet lain (excludeID
// untuk edit terhadap diri sendiri). Cadangan indeks unik di DB: cek dini ini
// menghasilkan pesan yang bisa dibaca, indeksnya menutup balapan.
func (r *FleetRepo) FleetDiggerTaken(digger string, excludeID uint) (bool, error) {
	var n int64
	q := r.db.Model(&model.FleetSetting{}).Where("digger_code = ?", digger)
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	err := q.Count(&n).Error
	return n > 0, err
}

// MissingUnitCodes — kode yang TIDAK ada di units_db.
func (r *FleetRepo) MissingUnitCodes(codes []string) ([]string, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	var found []string
	if err := r.db.Model(&model.UnitDb{}).Where("code IN ?", codes).Pluck("code", &found).Error; err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(found))
	for _, c := range found {
		have[c] = true
	}
	var missing []string
	for _, c := range codes {
		if !have[c] {
			missing = append(missing, c)
		}
	}
	return missing, nil
}

// UnitsInOtherFleets — kode yang sudah terdaftar pada formasi fleet LAIN
// (invariant: satu unit satu fleet).
func (r *FleetRepo) UnitsInOtherFleets(codes []string, excludeID uint) ([]string, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	var clash []string
	q := r.db.Model(&model.FleetSettingUnit{}).Where("unit_code IN ?", codes)
	if excludeID > 0 {
		q = q.Where("fleet_setting_id <> ?", excludeID)
	}
	err := q.Pluck("unit_code", &clash).Error
	return clash, err
}

func (r *FleetRepo) DeleteFleetSetting(id uint) error {
	r.db.Where("fleet_setting_id = ?", id).Delete(&model.FleetSettingUnit{})
	return r.db.Where("id = ?", id).Delete(&model.FleetSetting{}).Error
}

func (r *FleetRepo) GetAllocations(date, shift string) ([]model.FleetAlloc, error) {
	var allocs []model.FleetAlloc
	q := r.db.Model(&model.FleetAlloc{})
	if date != "" {
		q = q.Where("alloc_date = ?", date)
	}
	if shift != "" {
		q = q.Where("shift = ?", shift)
	}
	err := q.Order("id ASC").Find(&allocs).Error
	if err != nil {
		return nil, err
	}

	// Load operators for each allocation
	for i := range allocs {
		var ops []model.FleetAllocOperator
		r.db.Where("allocation_id = ?", allocs[i].ID).Find(&ops)
		units := make(map[string]string)
		for _, op := range ops {
			units[op.UnitCode] = op.OperatorNIK
		}
		allocs[i].Units = units
	}

	return allocs, nil
}

// GetAllocationOperators returns operator NIK per unit code for a date+shift
func (r *FleetRepo) GetAllocationOperators(date, shift string) (map[string]string, error) {
	var allocs []model.FleetAlloc
	q := r.db.Model(&model.FleetAlloc{})
	if date != "" {
		q = q.Where("alloc_date = ?", date)
	}
	if shift != "" {
		q = q.Where("shift = ?", shift)
	}
	if err := q.Find(&allocs).Error; err != nil {
		return nil, err
	}

	result := make(map[string]string)
	for _, a := range allocs {
		var ops []model.FleetAllocOperator
		r.db.Where("allocation_id = ?", a.ID).Find(&ops)
		for _, op := range ops {
			result[op.UnitCode] = op.OperatorNIK
		}
	}
	return result, nil
}

// GetOperatorNameByNIK returns employee name for a NIK
func (r *FleetRepo) GetOperatorNameByNIK(nik string) string {
	var emp model.Employee
	if err := r.db.Select("name").Where("nik = ?", nik).First(&emp).Error; err != nil {
		return ""
	}
	return emp.Name
}

// AutoAllocate performs auto allocation with operator matching
func (r *FleetRepo) AutoAllocate(date, shift string) error {
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	if shift == "" {
		shift = "pagi"
	}

	fleets, err := r.GetFleetSettings()
	if err != nil {
		return err
	}

	// Load available units (active, not breakdown, not standby)
	var units []model.UnitDb
	if err := r.db.Where("is_active = ? AND is_breakdown = ? AND is_standby = ?", true, false, false).Find(&units).Error; err != nil {
		return err
	}
	unitByCode := make(map[string]model.UnitDb)
	for _, u := range units {
		unitByCode[u.Code] = u
	}

	// Load active operators with competencies
	type EmpComp struct {
		NIK       string
		Name      string
		ClassName string
		Expiry    string
	}
	var empComps []EmpComp
	if err := r.db.Table("employees").
		Select("employees.nik, employees.name, employee_competencies.class_name, employee_competencies.expiry_date").
		Joins("JOIN employee_competencies ON employee_competencies.employee_id = employees.id").
		Where("employees.status = ?", "aktif").
		Scan(&empComps).Error; err != nil {
		return err
	}

	// Aturan kelayakan MVP (28 Agu 2026) — inti produk: mengurangi idle time
	// unit tanpa pasangan operator. Operator hanya boleh dipasangkan bila
	// KETIGANYA terpenuhi pada tanggal alokasi:
	//   1. kompetensi Type EGI cocok & belum kedaluwarsa (dicek di loop),
	//   2. PUNYA data hadir     — attendance_logs berstatus hadir/terlambat,
	//   3. PUNYA data Jam Tidur — baris FTW berstatus fit/istirahat
	//      (istirahat = kurang tidur 4j-5j29, TETAP layak setelah istirahat
	//      1-2 jam — keputusan user 29 Agu 2026; "spare" tidak pernah
	//      tersimpan, ia status turunan fit+hadir saat baca).
	// Ketiadaan data dihitung TIDAK layak — dulu operator tanpa baris FTW
	// lolos diam-diam dan kehadiran tidak dicek sama sekali.
	ftwFit := make(map[string]bool)
	var ftwLogs []model.FTWRecord
	r.db.Select("employee_nik, status").Where("log_date = ?", date).Find(&ftwLogs)
	for _, l := range ftwLogs {
		if l.St == model.FTWStatusFit || l.St == model.FTWStatusIstirahat {
			ftwFit[l.NIK] = true
		}
	}

	hadir := make(map[string]bool)
	type attRow struct {
		NIK string `gorm:"column:employee_nik"`
		St  string `gorm:"column:status"`
	}
	var attRows []attRow
	r.db.Table("attendance_logs").Select("employee_nik, status").
		Where("attendance_date = ?", date).Scan(&attRows)
	for _, a := range attRows {
		if a.St == "hadir" || a.St == "terlambat" {
			hadir[a.NIK] = true
		}
	}

	// Build operator competency map: nik -> []class (only non-expired competencies)
	today := time.Now().Format("2006-01-02")
	opClasses := make(map[string][]string)
	for _, e := range empComps {
		// Skip expired competency (same as FE validKomp check)
		if e.Expiry != "" && e.Expiry < today {
			continue
		}
		if _, ok := opClasses[e.NIK]; !ok {
			opClasses[e.NIK] = []string{}
		}
		opClasses[e.NIK] = append(opClasses[e.NIK], e.ClassName)
	}

	// Delete existing allocation for this date+shift to re-allocate cleanly
	r.db.Where("alloc_date = ? AND shift = ?", date, shift).Delete(&model.FleetAlloc{})

	usedOps := make(map[string]bool)

	for _, f := range fleets {
		if !f.Active {
			continue
		}
		alloc := model.FleetAlloc{
			Date:   date,
			Shift:  shift,
			FlID:   f.ID,
			Digger: f.Digger,
			Loc:    f.Loc,
			Bus:    f.Bus,
		}
		if err := r.db.Create(&alloc).Error; err != nil {
			return err
		}

		// Assign operators to each unit in the fleet
		unitCodes := append([]string{f.Digger}, f.Units...)
		for _, code := range unitCodes {
			u, ok := unitByCode[code]
			if !ok {
				continue
			}
			// Find an operator whose competency matches the unit's EGI type
			tegi := typeiEgi(u.EGI)
			nik := ""
			for opNik, classes := range opClasses {
				if usedOps[opNik] {
					continue
				}
				// Aturan MVP: wajib HADIR dan FIT — tanpa data = tidak layak
				if !hadir[opNik] || !ftwFit[opNik] {
					continue
				}
				for _, cls := range classes {
					if cls == tegi {
						nik = opNik
						break
					}
				}
				if nik != "" {
					break
				}
			}
			if nik == "" {
				continue
			}
			usedOps[nik] = true
			r.db.Create(&model.FleetAllocOperator{
				AllocationID: alloc.ID,
				UnitCode:     code,
				OperatorNIK:  nik,
			})
		}
	}
	return nil
}

// SaveAllocation saves manual allocation: deletes existing allocation for date+shift, then creates new
func (r *FleetRepo) SaveAllocation(date, shift string, units map[string]string) error {
	// Delete existing allocation + operators for this date+shift
	var allocs []model.FleetAlloc
	if err := r.db.Where("alloc_date = ? AND shift = ?", date, shift).Find(&allocs).Error; err != nil {
		return err
	}
	for _, a := range allocs {
		r.db.Where("allocation_id = ?", a.ID).Delete(&model.FleetAllocOperator{})
		r.db.Delete(&a)
	}

	// Create new allocation
	alloc := model.FleetAlloc{
		Date:  date,
		Shift: shift,
	}
	if err := r.db.Create(&alloc).Error; err != nil {
		return err
	}

	// Save operators for each unit
	for code, nik := range units {
		if nik == "" {
			continue
		}
		if err := r.db.Create(&model.FleetAllocOperator{
			AllocationID: alloc.ID,
			UnitCode:     code,
			OperatorNIK:  nik,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// egiTypeSet = Type EGI kanonik (kosakata master_egi_types & kompetensi
// SIMPER operator). Dipakai guard idempoten typeiEgi.
var egiTypeSet = map[string]bool{
	"BUS": true, "COMPACTOR": true, "D6-D85SS": true, "D8-155": true,
	"D9-375": true, "DRILL": true, "FUEL TRUCK": true, "GRADER": true,
	"HD 465 / 773": true, "HD 785 / 777": true, "LIGHT VEHICLE": true,
	"MANHAUL": true, "PC 1200": true, "PC 1250": true, "PC 200": true,
	"PC 2000": true, "PC 2600": true, "PC 350": true, "PC 470": true,
	"PC 6020": true, "PC 870": true, "SANY SYZ 440": true,
	"SCANIA P410": true, "SKT105": true, "SKT130": true, "SPARE": true,
	"SUPPORT TRUCK": true, "VOLVO": true, "WATER TRUCK": true,
}

// typeiEgi maps unit EGI model to competency class name (same logic as FE typeOfEgi)
//
// IDEMPOTEN: nilai yang SUDAH Type EGI kanonik dikembalikan apa adanya —
// form Database Unit kini menyimpan Type EGI langsung ke kolom egi
// (29 Agu 2026), dan tanpa guard ini "GRADER"/"BUS"/"DRILL"/"SUPPORT TRUCK"
// jatuh ke fallback "SPARE" sehingga unitnya tidak pernah cocok dengan
// kompetensi operator mana pun. Baris lama ber-model mentah tetap heuristik.
func typeiEgi(egi string) string {
	e := strings.ToUpper(strings.TrimSpace(egi))
	if egiTypeSet[e] {
		return e
	}
	switch {
	case containsAny(e, "WT", "-WT", "SYM3256", "FM260"):
		return "WATER TRUCK"
	case containsAny(e, "FT"):
		return "FUEL TRUCK"
	case containsAny(e, "ST", "CT", "XTREM", "WB4300"):
		return "SUPPORT TRUCK"
	case containsAny(e, "MH", "-MH"):
		return "MANHAUL"
	case containsAny(e, "F84G"):
		return "BUS"
	case containsAny(e, "TRITON", "PAJERO", "COLDDIESEL", "FE71"):
		return "LIGHT VEHICLE"
	case containsAny(e, "785", "777"):
		return "HD 785 / 777"
	case containsAny(e, "465", "773", "TR60"):
		return "HD 465 / 773"
	case containsAny(e, "R100E"):
		return "VOLVO"
	case containsAny(e, "SKT130"):
		return "SKT130"
	case containsAny(e, "SKT105"):
		return "SKT105"
	case containsAny(e, "SYZ440", "SYZ320"):
		return "SANY SYZ 440"
	case containsAny(e, "2600"):
		return "PC 2600"
	case containsAny(e, "2000"):
		return "PC 2000"
	case containsAny(e, "1250"):
		return "PC 1250"
	case containsAny(e, "1200"):
		return "PC 1200"
	case containsAny(e, "6020"):
		return "PC 6020"
	case containsAny(e, "870", "SY750"):
		return "PC 870"
	case containsAny(e, "470"):
		return "PC 470"
	case containsAny(e, "ZX350", "350", "SY365"):
		return "PC 350"
	case containsAny(e, "ZX210", "ZX200", "PC200", "200-LA", "SY215", "215"):
		return "PC 200"
	case containsAny(e, "D375", "D9"):
		return "D9-375"
	case containsAny(e, "D155", "D8T", "D360"):
		return "D8-155"
	case containsAny(e, "D6", "D85", "D260"):
		return "D6-D85SS"
	case containsAny(e, "GD825", "GD755", "16GC", "14M"):
		return "GRADER"
	case containsAny(e, "P410", "P460"):
		return "SCANIA P410"
	case containsAny(e, "DM30"):
		return "DRILL"
	case containsAny(e, "BW2"):
		return "COMPACTOR"
	default:
		return "SPARE"
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0 {
			return true
		}
	}
	return false
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func (r *FleetRepo) GetUnitDB() ([]model.UnitDb, error) {
	var units []model.UnitDb
	err := r.db.Order("code ASC").Find(&units).Error
	return units, err
}

// Product dikunci HURUF KAPITAL di semua jalur tulis unit (create/update/
// impor) — dropdown Product form unit membaca master Product/Merek yang juga
// kapital; tanpa ini "Hitachi" dan "HITACHI" hidup berdampingan sebagai dua
// nilai berbeda. Data lama diseragamkan migrasi 000029.
func (r *FleetRepo) CreateUnitDB(u *model.UnitDb) error {
	u.Product = strings.ToUpper(strings.TrimSpace(u.Product))
	if err := r.db.Create(u).Error; err != nil {
		return err
	}
	r.ensureUnitStatusRow(u)
	return nil
}

// ensureUnitStatusRow: papan Status Unit memuat semua unit AKTIF (MVP: idle
// harus terlihat; selaras filter is_active migrasi 000024) — unit baru
// langsung diberi baris status; tanpa ini PUT status unit tersebut
// meng-update 0 baris tanpa suara. Konflik unit_code (balapan) memang
// diabaikan lewat ON CONFLICT; kegagalan lain dicatat ke log supaya unit
// yang tak muncul di papan bisa dilacak.
func (r *FleetRepo) ensureUnitStatusRow(u *model.UnitDb) {
	if !u.Active {
		return
	}
	status := "ready"
	switch {
	case u.Breakdown:
		status = "breakdown"
	case u.Standby:
		status = "standby"
	}
	typeInfo := strings.Trim(strings.TrimSpace(u.EGI+" · "+u.Product), "· ")
	// unit_statuses.type_info VARCHAR(150), sumbernya egi+product 2×VARCHAR(100)
	if runes := []rune(typeInfo); len(runes) > 150 {
		typeInfo = string(runes[:150])
	}
	loc := u.Loc
	if loc == "" {
		loc = u.Area
	}
	if err := r.db.Exec(`INSERT INTO unit_statuses (unit_code, type_info, status, location, updated_note)
		VALUES (?, ?, ?, ?, '') ON CONFLICT (unit_code) DO NOTHING`,
		u.Code, typeInfo, status, loc).Error; err != nil {
		log.Printf("ensureUnitStatusRow %s: %v", u.Code, err)
	}
}

func (r *FleetRepo) UpdateUnitDB(u *model.UnitDb) error {
	u.Product = strings.ToUpper(strings.TrimSpace(u.Product))
	return r.db.Model(&model.UnitDb{}).Where("code = ?", u.Code).
		Select("egi", "product", "class_name", "category", "work_area", "is_active", "is_standby", "is_breakdown", "location", "upd_date", "upd_by").
		Updates(u).Error
}

func (r *FleetRepo) DeleteUnitDB(id uint) error {
	return r.db.Where("id = ?", id).Delete(&model.UnitDb{}).Error
}

// DeleteUnitDBByCode deletes a unit DB entry by unit code. Baris papan
// status + riwayatnya ikut dihapus — ensureUnitStatusRow membuatnya
// otomatis saat create, jadi tanpa ini unit terhapus meninggalkan baris
// yatim di papan Status Unit.
func (r *FleetRepo) DeleteUnitDBByCode(code string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("code = ?", code).Delete(&model.UnitDb{}).Error; err != nil {
			return err
		}
		if err := tx.Where("unit_code = ?", code).Delete(&model.UnitStatusRow{}).Error; err != nil {
			return err
		}
		return tx.Where("unit_code = ?", code).Delete(&model.UnitHistoryRow{}).Error
	})
}

func (r *FleetRepo) BulkCreateUnitDB(units []model.UnitDb) (imported int, skipped int, rowErrors []string, err error) {
	for _, u := range units {
		u.Product = strings.ToUpper(strings.TrimSpace(u.Product))
		var count int64
		r.db.Model(&model.UnitDb{}).Where("code = ?", u.Code).Count(&count)
		if count > 0 {
			r.db.Model(&model.UnitDb{}).Where("code = ?", u.Code).Updates(map[string]interface{}{
				"class_name": u.Cls,
				"egi":        u.EGI,
				"product":    u.Product,
				"work_area":  u.Area,
				"location":   u.Loc,
				"upd_date":   u.Upd,
				"upd_by":     u.By,
			})
			skipped++
			rowErrors = append(rowErrors, fmt.Sprintf("Code %q: already exists, updated record", u.Code))
		} else {
			if err := r.db.Create(&u).Error; err == nil {
				r.ensureUnitStatusRow(&u)
				imported++
			} else {
				skipped++
				rowErrors = append(rowErrors, fmt.Sprintf("Code %q: %v", u.Code, err))
			}
		}
	}
	return imported, skipped, rowErrors, nil
}
