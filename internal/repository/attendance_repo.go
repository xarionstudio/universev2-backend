package repository

import (
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"universev/internal/model"
)

type AttendanceRepo struct {
	db *gorm.DB
}

func NewAttendanceRepo(db *gorm.DB) *AttendanceRepo {
	return &AttendanceRepo{db: db}
}

type attendanceJoinResult struct {
	model.AttendanceRow
	EmpName string `gorm:"column:emp_name"`
	EmpDept string `gorm:"column:emp_dept"`
}

func (r *AttendanceRepo) GetLogsByDate(dateStr string) ([]model.AttendanceRow, error) {
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}

	var results []attendanceJoinResult
	err := r.db.Table("attendance_logs").
		Select("attendance_logs.*, employees.name as emp_name, employees.dept as emp_dept").
		Joins("LEFT JOIN employees ON employees.nik = attendance_logs.employee_nik").
		Where("attendance_logs.attendance_date = ?", dateStr).
		Order("employees.name ASC").
		Scan(&results).Error

	if err != nil {
		return nil, err
	}

	rows := make([]model.AttendanceRow, len(results))
	for i, res := range results {
		row := res.AttendanceRow
		row.Name = res.EmpName
		row.Dept = res.EmpDept
		rows[i] = row
	}

	return rows, nil
}

func deriveShiftCode() string {
	hour := time.Now().Hour()
	// Day shift: 04:00 - 17:59, Night shift: 18:00 - 03:59
	if hour >= 4 && hour < 18 {
		return "D"
	}
	return "N"
}

func (r *AttendanceRepo) GetLogsRange(from, to string) ([]model.AttendanceRow, error) {
	var results []attendanceJoinResult
	err := r.db.Table("attendance_logs").
		Select("attendance_logs.*, employees.name as emp_name, employees.dept as emp_dept").
		Joins("LEFT JOIN employees ON employees.nik = attendance_logs.employee_nik").
		Where("attendance_logs.attendance_date BETWEEN ? AND ?", from, to).
		Order("attendance_logs.attendance_date DESC, employees.name ASC").
		Scan(&results).Error

	if err != nil {
		return nil, err
	}

	rows := make([]model.AttendanceRow, len(results))
	for i, res := range results {
		row := res.AttendanceRow
		row.Name = res.EmpName
		row.Dept = res.EmpDept
		rows[i] = row
	}

	return rows, nil
}

func (r *AttendanceRepo) RecordCheckIn(nik, machine string) (*model.AttendanceRow, error) {
	today := time.Now().Format("2006-01-02")
	nowTime := time.Now().Format("15:04")
	sc := deriveShiftCode()

	// Catatan balapan-insert: lihat RecordScanWithTimestamp.
	for attempt := 0; ; attempt++ {
		var row model.AttendanceRow
		err := r.db.Where("employee_nik = ? AND attendance_date = ?", nik, today).First(&row).Error
		if err == gorm.ErrRecordNotFound {
			row = model.AttendanceRow{
				NIK:  nik,
				Date: today,
				Code: sc,
				In:   nowTime,
				InM:  machine,
				St:   "hadir",
			}
			if cerr := r.db.Create(&row).Error; cerr != nil {
				if isUniqueViolationErr(cerr) && attempt == 0 {
					continue
				}
				return nil, cerr
			}
		} else if err == nil {
			row.In = nowTime
			row.InM = machine
			row.St = "hadir"
			if err := r.db.Save(&row).Error; err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}

		return &row, nil
	}
}

func (r *AttendanceRepo) RecordCheckOut(nik, machine string) (*model.AttendanceRow, error) {
	today := time.Now().Format("2006-01-02")
	nowTime := time.Now().Format("15:04")
	shiftCode := deriveShiftCode()

	// Catatan balapan-insert: lihat RecordScanWithTimestamp.
	for attempt := 0; ; attempt++ {
		var row model.AttendanceRow
		err := r.db.Where("employee_nik = ? AND attendance_date = ?", nik, today).First(&row).Error
		if err == gorm.ErrRecordNotFound {
			row = model.AttendanceRow{
				NIK:  nik,
				Date: today,
				Code: shiftCode,
				Out:  nowTime,
				OutM: machine,
				St:   "hadir",
			}
			if cerr := r.db.Create(&row).Error; cerr != nil {
				if isUniqueViolationErr(cerr) && attempt == 0 {
					continue
				}
				return nil, cerr
			}
		} else if err == nil {
			row.Out = nowTime
			row.OutM = machine
			if err := r.db.Save(&row).Error; err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}

		return &row, nil
	}
}

func deriveShiftCodeForTime(t time.Time) string {
	hour := t.Hour()
	if hour >= 4 && hour < 18 {
		return "D"
	}
	return "N"
}

// deriveShiftCodeForClock menderivasi kode shift D/N dari jam "HH:MM".
// Day shift: 04:00 - 17:59, Night shift: 18:00 - 03:59 (sama dengan
// deriveShiftCodeForTime, tapi murni dari string jam agar bisa diuji tanpa DB).
func deriveShiftCodeForClock(clock string) string {
	parts := strings.SplitN(strings.TrimSpace(clock), ":", 2)
	hour, err := strconv.Atoi(parts[0])
	if err != nil {
		return "D" // jam absen selalu hasil Format("15:04"); fallback defensif saja
	}
	if hour >= 4 && hour < 18 {
		return "D"
	}
	return "N"
}

// scanState adalah bagian baris absen yang bisa berubah karena satu scan
// fingerprint. Dipisah sebagai struct murni supaya logika keputusan jendela
// shift bisa diuji tanpa database.
type scanState struct {
	Code string // kode shift (D/N hasil derivasi, atau kode roster dari SyncAttendanceBoard)
	In   string // jam scan paling awal "HH:MM" ("" = belum ada scan)
	InM  string // mesin yang mencatat In
	Out  string // jam scan paling akhir "HH:MM" ("" = belum ada checkout sah)
	OutM string // mesin yang mencatat Out
	St   string // status ("hadir", "belum", dst)
}

// ── Jendela shift (aturan user 1 Sep 2026) ───────────────────────────────────
//
//	D (day-family): check-in mulai 04:00; di atas 06:00 = terlambat (tetap
//	  check-in selama < 18:00). Check-out MINIMAL 18:00 pada hari yang sama —
//	  scan di antara check-in dan 18:00 adalah scan tengah hari, bukan pulang.
//	N (nightshift): check-in mulai 16:00; di atas 18:00 = terlambat.
//	  Check-out MINIMAL 06:00 pada HARI BERIKUTNYA — scan [06:00,16:00) pagi
//	  esoknya digiring attributeScan ke baris kemarin.
//
// Ambang terlambatnya sendiri ada di isLateShift (dipakai SyncAttendanceBoard).

func isNightCode(code string) bool {
	return strings.EqualFold(strings.TrimSpace(code), "N")
}

// clockAtLeast: t >= ref (keduanya "HH:MM").
func clockAtLeast(t, ref string) bool {
	return t == ref || laterThan(t, ref)
}

// attributeScan memilih baris absen untuk satu scan: 0 = tanggal scan,
// -1 = kemarin (checkout nightshift). Scan pagi [06:00,16:00) milik checkout
// N kemarin dan MENANG atas tafsir "check-in terlambat hari ini" — pulang
// shift malam terjadi tiap pagi, sedangkan roster N lalu kerja pagi esoknya
// praktis tidak ada.
//
// HANYA kode ROSTER kemarin yang dipercaya — bukan kode baris absen hasil
// derivasi. Fallback ke kode baris pernah dicoba dan menimbulkan kaskade
// baris phantom yang bergantung urutan proses scan (temuan review 1 Sep):
// pekerja malam TANPA roster memakai lipatan FIRST/LAST lama yang bebas
// urutan, bukan jendela shift.
func attributeScan(clock, rosterYesterday string) int {
	if isNightCode(rosterYesterday) &&
		clockAtLeast(clock, "06:00") && laterThan("16:00", clock) {
		return -1
	}
	return 0
}

// applyScanShiftAware melipat satu scan ke state baris dengan jendela shift.
//
//	nightCheckout=true  → baris N kemarin: Out = scan PALING AKHIR di jendela
//	                      [06:00,16:00) pagi ini (atribusi menjamin rentangnya).
//	nightCheckout=false → baris hari ini:
//	  N          : In = scan paling awal >= 16:00; scan lain diabaikan.
//	  day-family : In = scan paling awal di [04:00,18:00);
//	               Out = scan paling akhir >= 18:00; scan < 04:00 diabaikan.
//
// Worker fingerprint mereplay SELURUH log mesin tiap tarikan, jadi fungsi ini
// idempoten dan bebas urutan: himpunan scan yang sama, urutan apa pun, selalu
// berakhir pada In = min(jendela-in), Out = max(jendela-out).
// rosterCode "" berarti tidak ber-roster: pakai kode baris; masih kosong juga
// → derivasi D/N dari jam scan.
func applyScanShiftAware(cur scanState, rosterCode, clock, machine string, nightCheckout bool) (scanState, bool) {
	next := cur

	setIn := func() (scanState, bool) {
		if cur.In == "" || laterThan(cur.In, clock) {
			next.In, next.InM = clock, machine
			next.St = "hadir"
			return next, true
		}
		return next, false
	}
	setOut := func() (scanState, bool) {
		if cur.Out == "" || laterThan(clock, cur.Out) {
			next.Out, next.OutM = clock, machine
			if next.St == "" {
				next.St = "hadir"
			}
			return next, true
		}
		return next, false
	}

	if nightCheckout {
		if next.Code == "" {
			next.Code = "N"
		}
		// EARLIEST menang: pekerja malam badge sekali saat pulang pagi; scan
		// yang datang belakangan di jendela ini (mis. 15:30 — datang awal
		// untuk shift N berikutnya) tidak boleh menimpa checkout sahnya.
		if cur.Out == "" || laterThan(cur.Out, clock) {
			next.Out, next.OutM = clock, machine
			if next.St == "" {
				next.St = "hadir"
			}
			return next, true
		}
		return next, false
	}

	// Jendela shift HANYA untuk yang ber-roster. Tanpa roster kita tidak tahu
	// shift sebenarnya — kode derivasi jam scan "lengket" pada scan pertama
	// yang kebetulan diproses membuat hasil bergantung urutan (temuan review
	// 1 Sep: baris N phantom permanen). Pekerja tanpa roster memakai lipatan
	// FIRST/LAST lama (applyScanFirstLast) lewat RecordScanWithTimestamp.
	code := strings.TrimSpace(rosterCode)
	if next.Code == "" {
		next.Code = code
	}

	if isNightCode(code) {
		if !clockAtLeast(clock, "16:00") {
			return next, false
		}
		return setIn()
	}

	switch {
	case !clockAtLeast(clock, "04:00"):
		return next, false
	case laterThan("18:00", clock):
		return setIn()
	default:
		return setOut()
	}
}

// applyScanFirstLast: lipatan FIRST/LAST untuk pekerja TANPA roster — In =
// scan paling awal, Out = scan paling akhir (>= 2 scan berbeda), kode D/N
// diderivasi ulang dari In supaya bebas urutan kedatangan. Jendela shift
// tidak berlaku di sini: aturan 1 Sep 2026 eksplisit untuk "yang terjadwal"
// (ber-roster D/N); tanpa roster, shift sebenarnya tidak diketahui.
func applyScanFirstLast(cur scanState, clock, machine string) (scanState, bool) {
	next := cur

	if (cur.In != "" && clock == cur.In) || (cur.Out != "" && clock == cur.Out) {
		return next, false
	}

	setIn := func(t, m string) {
		next.In = t
		next.InM = m
		if next.Code == "" || next.Code == "D" || next.Code == "N" {
			next.Code = deriveShiftCodeForClock(t)
		}
	}
	setOut := func(t, m string) {
		next.Out = t
		next.OutM = m
	}

	switch {
	case cur.In == "" && cur.Out == "":
		setIn(clock, machine)
		next.St = "hadir"
	case cur.In == "":
		if laterThan(cur.Out, clock) {
			setIn(clock, machine)
		} else {
			setIn(cur.Out, cur.OutM)
			setOut(clock, machine)
		}
		next.St = "hadir"
	case cur.Out == "":
		if laterThan(cur.In, clock) {
			setOut(cur.In, cur.InM)
			setIn(clock, machine)
		} else {
			setOut(clock, machine)
		}
	default:
		switch {
		case laterThan(cur.In, clock):
			setIn(clock, machine)
		case laterThan(clock, cur.Out):
			setOut(clock, machine)
		default:
			return next, false
		}
	}
	return next, true
}

// invalidShiftTimes menilai jam TERSIMPAN terhadap jendela shift. Nilai di
// luar jendela (mis. checkout 17:16 pada shift D — warisan logika FIRST/LAST
// lama) dibersihkan SyncAttendanceBoard; scan sahnya menempati kolom kembali
// lewat replay worker dengan aturan baru.
func invalidShiftTimes(code, in, out string) (badIn, badOut bool) {
	if isNightCode(code) {
		badIn = in != "" && !clockAtLeast(in, "16:00")
		badOut = out != "" && (!clockAtLeast(out, "06:00") || clockAtLeast(out, "16:00"))
		return
	}
	badIn = in != "" && (!clockAtLeast(in, "04:00") || clockAtLeast(in, "18:00"))
	badOut = out != "" && !clockAtLeast(out, "18:00")
	return
}

// RecordScanWithTimestamp mencatat satu scan fingerprint dengan semantik
// FIRST/LAST per (nik, tanggal kalender scan): In = scan paling awal, Out =
// scan paling akhir. Idempoten penuh — memutar ulang batch log yang sama
// (worker tidak menghapus memori mesin) tidak mengubah apa pun. Logika
// keputusan ada di applyScanFirstLast; fungsi ini hanya membungkus akses DB.
// isUniqueViolationErr melaporkan insert yang gagal karena unique index
// (employee_nik, attendance_date) — migrasi 000019. Artinya penulis lain
// keburu membuat baris hari itu di antara First dan Create kita; pemanggil
// harus mengulang lewat jalur update, bukan menganggapnya error sungguhan.
// String sqlite ikut dicek karena test memakai AutoMigrate di sqlite.
func isUniqueViolationErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "SQLSTATE 23505") ||
		strings.Contains(msg, "UNIQUE constraint failed")
}

// rosterCodeFor mengambil kode shift roster (nik, tanggal); berkas roster
// terbaru menang — selaras SyncAttendanceBoard. "" = tidak ber-roster.
func (r *AttendanceRepo) rosterCodeFor(nik, date string) string {
	var code string
	r.db.Table("roster_schedules").
		Select("shift_code").
		Where("employee_nik = ? AND schedule_date = ?", nik, date).
		Order("roster_file_id DESC").
		Limit(1).
		Scan(&code)
	return strings.TrimSpace(code)
}

// RecordScanWithTimestamp mencatat satu scan fingerprint. Baris ber-ROSTER
// dilipat dengan jendela shift (applyScanShiftAware) dan scan pagi digiring
// attributeScan ke baris N kemarin; baris tanpa roster memakai lipatan
// FIRST/LAST lama (applyScanFirstLast). Kedua jalur idempoten — worker
// mereplay seluruh log mesin tiap tarikan.
func (r *AttendanceRepo) RecordScanWithTimestamp(nik, machine string, timestamp time.Time) (*model.AttendanceRow, error) {
	dateStr := timestamp.Format("2006-01-02")
	timeStr := timestamp.Format("15:04")

	// Atribusi: scan pagi milik checkout N kemarin (roster saja — lihat
	// attributeScan), selainnya milik hari ini.
	yesterday := timestamp.AddDate(0, 0, -1).Format("2006-01-02")
	yestCode := r.rosterCodeFor(nik, yesterday)
	targetDate := dateStr
	rosterCode := r.rosterCodeFor(nik, dateStr)
	nightCheckout := false
	if attributeScan(timeStr, yestCode) == -1 {
		targetDate = yesterday
		rosterCode = yestCode
		nightCheckout = true
	}
	useShiftWindows := nightCheckout || rosterCode != ""
	fold := func(cur scanState) (scanState, bool) {
		if useShiftWindows {
			return applyScanShiftAware(cur, rosterCode, timeStr, machine, nightCheckout)
		}
		return applyScanFirstLast(cur, timeStr, machine)
	}

	// First→Create di bawah balapan dengan penulis lain kini gagal di unique
	// index alih-alih menciptakan baris kembar. Kalah sekali → ulangi dari
	// awal: barisnya kini ada, jadi percobaan kedua mengambil jalur update.
	for attempt := 0; ; attempt++ {
		var row model.AttendanceRow
		err := r.db.Where("employee_nik = ? AND attendance_date = ?", nik, targetDate).First(&row).Error
		switch {
		case err == gorm.ErrRecordNotFound:
			st, changed := fold(scanState{})
			if !changed {
				// scan di luar jendela mana pun (mis. 03:30 untuk shift D) dan
				// belum ada baris — tidak ada yang perlu dicatat
				return nil, nil
			}
			row = model.AttendanceRow{
				NIK:  nik,
				Date: targetDate,
				Code: st.Code,
				In:   st.In,
				InM:  st.InM,
				Out:  st.Out,
				OutM: st.OutM,
				St:   st.St,
			}
			if cerr := r.db.Create(&row).Error; cerr != nil {
				if isUniqueViolationErr(cerr) && attempt == 0 {
					continue
				}
				return nil, cerr
			}
		case err == nil:
			st, changed := fold(scanState{
				Code: row.Code,
				In:   row.In,
				InM:  row.InM,
				Out:  row.Out,
				OutM: row.OutM,
				St:   row.St,
			})
			if !changed {
				return &row, nil
			}
			row.Code = st.Code
			row.In = st.In
			row.InM = st.InM
			row.Out = st.Out
			row.OutM = st.OutM
			row.St = st.St
			if err := r.db.Save(&row).Error; err != nil {
				return nil, err
			}
		default:
			return nil, err
		}

		return &row, nil
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Attendance status engine (single source of truth)
//
// Dashboard, Display TV and the roster attendance page all read rows from
// attendance_logs. Previously those rows only existed after someone checked in
// and always carried st="hadir", so "belum"/"off"/"terlambat" were never shown
// and numbers diverged across modules. These helpers rebuild the attendance
// board for a date from the roster (roster_schedules) + real clock-in/out logs
// and persist the computed status, so every reader agrees.
// ─────────────────────────────────────────────────────────────────────────────

// isWorkingShift reports whether a roster shift code expects a clocked-in work
// shift. Leave/sick/off codes mark the employee as "off" (no check-in expected).
func isWorkingShift(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "OFF", "CR", "AL", "LWP", "LWOP", "PH", "PHD",
		"S", "A",
		"MCU", "MCR", "MCUF", "ISM", "OBC", "KRT",
		"TGS", "DNS", "TRV", "TR", "TRS", "IN",
		"TERM", "EOC", "RSG":
		return false
	default:
		return true
	}
}

// laterThan compares "HH:MM" strings; true when t is strictly after ref.
func laterThan(t, ref string) bool {
	parse := func(s string) (int, int, bool) {
		parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
		if len(parts) != 2 {
			return 0, 0, false
		}
		h, e1 := strconv.Atoi(parts[0])
		m, e2 := strconv.Atoi(parts[1])
		if e1 != nil || e2 != nil {
			return 0, 0, false
		}
		return h, m, true
	}
	th, tm, ok1 := parse(t)
	rh, rm, ok2 := parse(ref)
	if !ok1 || !ok2 {
		return false
	}
	return th > rh || (th == rh && tm > rm)
}

// isLateShift decides whether a check-in is late for the given shift code.
// Day shifts (D, R, STB, …) start at 06:00; night shift (N) starts at 18:00.
func isLateShift(code, inTime string) bool {
	if strings.EqualFold(strings.TrimSpace(code), "N") {
		return laterThan(inTime, "18:00")
	}
	return laterThan(inTime, "06:00")
}

// withinCleanupWindow: tanggal dalam 7 hari terakhir (inklusif hari ini,
// termasuk tanggal depan) — batas aman pembersihan nilai warisan.
func withinCleanupWindow(dateStr string) bool {
	d, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return false
	}
	return !d.Before(time.Now().AddDate(0, 0, -7).Truncate(24 * time.Hour))
}

// SyncAttendanceBoard ensures attendance_logs has one row per roster-scheduled
// employee for the date with a consistent computed status. It never deletes
// existing rows and never downgrades an existing "unfit" status.
func (r *AttendanceRepo) SyncAttendanceBoard(dateStr string) error {
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}

	// Roster shift code of each employee scheduled on this date. When a date is
	// covered by several roster files (e.g. month boundary), the latest wins.
	type schedRow struct {
		NIK  string
		Code string
	}
	var rows []schedRow
	err := r.db.Table("roster_schedules").
		Select("roster_schedules.employee_nik AS nik, roster_schedules.shift_code AS code").
		Joins("JOIN roster_files ON roster_files.id = roster_schedules.roster_file_id").
		Where("roster_schedules.schedule_date = ?", dateStr).
		Order("roster_schedules.roster_file_id DESC").
		Scan(&rows).Error
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil // no roster for this date — leave existing rows untouched
	}

	// Tag kolom WAJIB di sini: tanpa tag, GORM menebak nama kolom dari nama
	// field (nik/in/in_m/...) yang tidak ada di attendance_logs, lalu diam-diam
	// membuang semua nilai — lg selalu kosong, dan setiap karyawan ber-roster
	// ditulis "belum" menimpa "hadir" hasil tarikan mesin fingerprint.
	type logRow struct {
		NIK  string `gorm:"column:employee_nik"`
		In   string `gorm:"column:check_in"`
		InM  string `gorm:"column:check_in_machine"`
		Out  string `gorm:"column:check_out"`
		OutM string `gorm:"column:check_out_machine"`
		St   string `gorm:"column:status"`
	}
	var logs []logRow
	// Unique index (employee_nik, attendance_date) — migrasi 000019 — menjamin
	// tidak ada baris kembar. ORDER BY ini dipertahankan sebagai lapis
	// pengaman untuk DB yang belum termigrasi: baris ber-check_in dipindai
	// terakhir dan memenangkan logMap, sehingga scan hadir tidak kalah oleh
	// baris kosong kembarannya.
	if err := r.db.Table("attendance_logs").
		Where("attendance_date = ?", dateStr).
		Order("(check_in IS NOT NULL AND check_in <> '') ASC, id ASC").
		Scan(&logs).Error; err != nil {
		return err
	}
	logMap := make(map[string]logRow, len(logs))
	for _, l := range logs {
		logMap[l.NIK] = l
	}

	// rows terurut roster_file_id DESC; tanpa dedup, iterasi TERAKHIR (berkas
	// TERTUA) yang menang — kebalikan dari niat "the latest wins" di atas.
	// Karyawan yang muncul di beberapa berkas roster hanya diproses sekali,
	// memakai baris pertamanya (berkas terbaru).
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if _, dup := seen[row.NIK]; dup {
			continue
		}
		seen[row.NIK] = struct{}{}

		lg, _ := logMap[row.NIK]

		// Jam di luar jendela shift (aturan 1 Sep 2026) = warisan logika lama
		// — dibersihkan supaya status tidak dihitung dari nilai yang tidak
		// sah; scan aslinya kembali lewat replay worker dengan aturan baru.
		//
		// HANYA 7 hari terakhir: replay worker cuma menjangkau log yang masih
		// ada di memori mesin. Menghapus jam di sejarah lama (sync range bisa
		// mundur ratusan hari dari GET read-only) berarti kehilangan permanen
		// tanpa jalan pulang — riwayat lama dibiarkan apa adanya.
		badIn, badOut := false, false
		if isWorkingShift(row.Code) && withinCleanupWindow(dateStr) {
			badIn, badOut = invalidShiftTimes(row.Code, lg.In, lg.Out)
			if badIn {
				lg.In, lg.InM = "", ""
			}
			if badOut {
				lg.Out, lg.OutM = "", ""
			}
		}

		st := lg.St
		if !isWorkingShift(row.Code) {
			if st != "unfit" { // never downgrade an existing unfit
				st = "off"
			}
		} else if st != "unfit" { // never downgrade an existing unfit
			switch {
			case lg.In == "":
				st = "belum"
			case isLateShift(row.Code, lg.In):
				st = "terlambat"
			default:
				st = "hadir"
			}
		}
		if st == "" {
			st = "off"
		}

		updates := map[string]interface{}{
			"status":     st,
			"shift_code": row.Code,
		}
		if lg.In != "" {
			updates["check_in"] = lg.In
			updates["check_in_machine"] = lg.InM
		} else if badIn {
			updates["check_in"] = ""
			updates["check_in_machine"] = ""
		}
		if lg.Out != "" {
			updates["check_out"] = lg.Out
			updates["check_out_machine"] = lg.OutM
		} else if badOut {
			updates["check_out"] = ""
			updates["check_out_machine"] = ""
		}

		res := r.db.Model(&model.AttendanceRow{}).
			Where("employee_nik = ? AND attendance_date = ?", row.NIK, dateStr).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			rec := model.AttendanceRow{
				NIK: row.NIK,
				Code: row.Code,
				Date: dateStr,
				St:   st,
				In:   lg.In,
				InM:  lg.InM,
				Out:  lg.Out,
				OutM: lg.OutM,
			}
			if err := r.db.Create(&rec).Error; err != nil {
				if !isUniqueViolationErr(err) {
					return err
				}
				// Kalah balapan create dengan sync serentak lain — barisnya
				// kini ada, tulis status lewat UPDATE seperti jalur utama.
				if uerr := r.db.Model(&model.AttendanceRow{}).
					Where("employee_nik = ? AND attendance_date = ?", row.NIK, dateStr).
					Updates(updates).Error; uerr != nil {
					return uerr
				}
			}
		}
	}
	return nil
}

// SyncAttendanceRange rebuilds the attendance board for every date in [from, to].
func (r *AttendanceRepo) SyncAttendanceRange(from, to string) error {
	if from == "" || to == "" {
		return nil
	}
	f, err := time.Parse("2006-01-02", from)
	if err != nil {
		return nil
	}
	t, err := time.Parse("2006-01-02", to)
	if err != nil {
		return nil
	}
	if t.Before(f) {
		f, t = t, f
	}
	// Guard against an unbounded loop on a bad range.
	if t.Sub(f) > 400*24*time.Hour {
		t = f.AddDate(0, 0, 400)
	}
	for day := f; !day.After(t); day = day.AddDate(0, 0, 1) {
		_ = r.SyncAttendanceBoard(day.Format("2006-01-02"))
	}
	return nil
}

