package service

import (
	"fmt"
	"sort"
	"strings"

	"universev/internal/dto"
	"universev/internal/export"
	"universev/internal/model"
	internalpkg "universev/internal/pkg"
)

/*
Impor Excel Data Karyawan + Kompetensi Alat Berat.

Dua langkah — Preview lalu Commit — dengan SATU jalur validasi
(buildPlan) yang dipakai keduanya: commit mem-parse dan memvalidasi ulang
berkasnya, bukan memercayai preview yang dikirim balik klien.

Yang divalidasi keras (memblokir commit):
  · NIK — wajib, angka saja, tidak boleh kembar di dalam berkas
  · Nama — wajib
  · Status — hanya aktif/cuti/nonaktif (CHECK constraint di DB)
  · Tanggal — harus terbaca; kolom DATE menolak teks
  · Type EGI kompetensi — harus ada di master Type EGI. INI YANG PALING
    PENTING: matcher alokasi otomatis (fleet_repo.typeiEgi) mencocokkan
    unit dengan employee_competencies.class_name, jadi Type EGI salah ketik
    tersimpan rapi tapi TIDAK PERNAH cocok — kompetensinya mati diam-diam.
  · Masa Berlaku kompetensi — wajib (expiry_date DATE NOT NULL) dan
    kompetensi kedaluwarsa memang dilewati matcher, jadi tanggalnya bukan
    hiasan

Yang hanya diperingatkan (tetap bisa di-commit):
  · Departemen tak dikenal pada karyawan BARU → baris ditahan ke Pending
    Registrasi, sesuai perilaku impor yang sudah berlaku
  · Posisi belum terdaftar → dibuat otomatis sebagai opsi
  · Eq. Class di berkas berbeda dengan induk Type EGI-nya di master →
    dikoreksi mengikuti master
*/

// Batas jumlah baris per berkas. Impor sebesar ini pun sudah jauh di atas
// satu site; batasnya ada supaya berkas rusak/raksasa tidak menghabiskan
// memori proses saat di-preview.
const maxImportRows = 5000

// kompPlan — kompetensi yang akan dipasang untuk satu NIK.
type kompPlan struct {
	comps []model.Competency
	// Label untuk preview ("HD 785 / 777 · 2027-03-01").
	labels []string
}

// importPlan — rencana lengkap satu berkas, hasil satu kali validasi.
type importPlan struct {
	preview dto.EmployeeImportPreview
	// Baris yang akan ditulis, sejajar dengan preview.Rows.
	writes []plannedWrite
	komp   map[string]*kompPlan
	// NIK yang kompetensinya BENAR-BENAR berbeda dari yang tersimpan.
	// Dibedakan dari `komp` supaya impor ulang berkas yang sama tidak
	// menghapus-lalu-menulis baris yang identik, dan supaya layar bisa
	// menyalakan tombol Import untuk berkas yang HANYA mengisi kompetensi
	// (data karyawannya sudah sama persis) — kasus paling lazim: karyawan
	// lama yang kode SIMPER-nya masih kosong.
	kompChanged map[string]bool
	// Posisi baru yang perlu dibuat sebagai opsi.
	newPositions []string
}

type plannedWrite struct {
	kind string // new | updated | unchanged | pending
	emp  model.Employee
	// Alasan pending (dipakai sebagai PendingRegistration.Reason).
	reason string
}

// kolom preview: nama tampil + pengambil nilai dari model, dipakai untuk
// menyusun daftar perubahan baris "updated".
var importFieldLabels = []struct {
	label string
	get   func(e model.Employee) string
}{
	{"Nama", func(e model.Employee) string { return e.Name }},
	{"Departemen", func(e model.Employee) string { return e.Dept }},
	{"Posisi", func(e model.Employee) string { return e.Pos }},
	{"Status", func(e model.Employee) string { return e.Status }},
	{"Perusahaan", func(e model.Employee) string { return e.Company }},
	{"Jenis Alat", func(e model.Employee) string { return e.Equip }},
	{"Simper", func(e model.Employee) string { return e.Simper }},
	{"Simper Exp", func(e model.Employee) string { return firstTen(e.SimperExp) }},
	{"Lisensi", func(e model.Employee) string { return e.License }},
	{"MCU", func(e model.Employee) string { return e.MCU }},
	{"Golongan Darah", func(e model.Employee) string { return e.Blood }},
	{"BPJS", func(e model.Employee) string { return e.BPJS }},
	{"Mess", func(e model.Employee) string { return e.Mess }},
	{"Kamar", func(e model.Employee) string { return e.Kamar }},
	{"No. HP", func(e model.Employee) string { return e.HP }},
	{"Kontak Darurat", func(e model.Employee) string { return e.Emergency }},
	{"Tgl Masuk", func(e model.Employee) string { return firstTen(e.Join) }},
	{"Tgl Exp", func(e model.Employee) string { return firstTen(e.Exp) }},
}

func firstTen(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// PreviewEmployeeImport memvalidasi berkas tanpa menulis apa pun.
func (s *EmployeeService) PreviewEmployeeImport(data []byte, fileName string) (*dto.EmployeeImportPreview, error) {
	plan, err := s.buildPlan(data, fileName)
	if err != nil {
		return nil, err
	}
	return &plan.preview, nil
}

// CommitEmployeeImport memvalidasi ULANG lalu menulis. Berkas yang masih
// punya error ditolak utuh — sebagian-masuk-sebagian-tidak adalah keadaan
// yang tidak bisa ditelusuri admin dari layar mana pun.
func (s *EmployeeService) CommitEmployeeImport(data []byte, fileName string) (*dto.EmployeeImportResult, error) {
	plan, err := s.buildPlan(data, fileName)
	if err != nil {
		return nil, err
	}
	if plan.preview.ErrorCount > 0 {
		return nil, fmt.Errorf("berkas masih memiliki %d baris bermasalah — perbaiki lalu unggah ulang", plan.preview.ErrorCount)
	}

	res := &dto.EmployeeImportResult{}

	// Posisi baru dulu, supaya karyawan yang memakainya langsung punya
	// opsi yang sah. Kegagalan (mis. kalah balapan unique) tidak
	// menghentikan impor — posisinya hanya tidak tercatat sebagai opsi.
	if s.settingsRepo != nil {
		for _, p := range plan.newPositions {
			if err := s.settingsRepo.CreateAuthOption(&model.AuthFormOption{
				Kind: "position", Name: p, Active: true,
			}); err == nil {
				res.PositionsCreated++
			}
		}
	}

	for _, w := range plan.writes {
		switch w.kind {
		case "pending":
			_ = s.repo.UpsertPending(&model.PendingRegistration{
				NIK:    w.emp.NIK,
				Name:   w.emp.Name,
				Dept:   w.emp.Dept,
				Pos:    w.emp.Pos,
				Reason: w.reason,
			})
			res.Pending++
			// Kompetensi baris pending TIDAK ditulis: karyawannya belum ada,
			// jadi tidak ada baris induk untuk digantung.
			delete(plan.komp, w.emp.NIK)
		case "new":
			e := w.emp
			if err := s.repo.Create(&e); err != nil {
				return nil, fmt.Errorf("gagal menyimpan NIK %s: %w", e.NIK, err)
			}
			s.repo.DeletePendingByNIK(e.NIK)
			res.Created++
		case "updated":
			e := w.emp
			if err := s.repo.Update(e.NIK, &e); err != nil {
				return nil, fmt.Errorf("gagal memperbarui NIK %s: %w", e.NIK, err)
			}
			res.Updated++
		case "unchanged":
			res.Unchanged++
		}
	}

	// Kompetensi ditulis paling akhir supaya karyawan baru sudah punya id.
	// UpdateCompetencies MENGGANTI seluruh daftar milik NIK itu — sama
	// dengan PUT /competencies dari form.
	for nik, kp := range plan.komp {
		if !plan.kompChanged[nik] {
			continue
		}
		if err := s.repo.UpdateCompetencies(nik, kp.comps); err != nil {
			return nil, fmt.Errorf("gagal menyimpan kompetensi NIK %s: %w", nik, err)
		}
		res.KompUpdated++
	}
	return res, nil
}

// buildPlan mem-parse dan memvalidasi berkas menjadi rencana tulis.
func (s *EmployeeService) buildPlan(data []byte, fileName string) (*importPlan, error) {
	parsed, err := export.ParseEmployeeImportFile(data)
	if err != nil {
		return nil, err
	}
	if len(parsed.Employees) == 0 && len(parsed.Competencies) == 0 {
		return nil, fmt.Errorf("berkas tidak berisi baris data")
	}
	if len(parsed.Employees) > maxImportRows || len(parsed.Competencies) > maxImportRows {
		return nil, fmt.Errorf("berkas melebihi %d baris — pecah menjadi beberapa berkas", maxImportRows)
	}

	deptSet := s.authOptionSet("department")
	posSet := s.authOptionSet("position")
	egiEq, egiNames := s.egiTypeIndex()

	// Seluruh karyawan dimuat sekali; per-baris GetByNIK akan berarti
	// ribuan query untuk satu berkas.
	existing := map[string]model.Employee{}
	if all, err := s.repo.List("", "", ""); err == nil {
		for _, e := range all {
			existing[e.NIK] = e
		}
	}

	plan := &importPlan{komp: map[string]*kompPlan{}, kompChanged: map[string]bool{}}
	pv := &plan.preview
	pv.FileName = fileName
	pv.KompSheetFound = parsed.KompSheetFound

	addErr := func(row int, nik, val, issue string) {
		pv.Errors = append(pv.Errors, dto.ImportIssue{
			Row: fmt.Sprintf("%d", row), NIK: nikOrDash(nik), Emp: val,
			Issue: issue, BadgeVariant: "danger", Badge: "Error",
		})
	}
	addWarn := func(row int, nik, val, issue, badge string) {
		pv.Warnings = append(pv.Warnings, dto.ImportIssue{
			Row: fmt.Sprintf("%d", row), NIK: nikOrDash(nik), Emp: val,
			Issue: issue, BadgeVariant: "warning", Badge: badge,
		})
	}

	// ── Sheet Karyawan ────────────────────────────────────────────────
	seenNIK := map[string]int{}
	posToCreate := map[string]bool{}
	// NIK yang sah di berkas ini — dipakai sheet Kompetensi untuk
	// mengizinkan kompetensi karyawan yang baru dibuat di berkas yang sama.
	fileNIK := map[string]bool{}
	// NIK yang ditahan ke Pending Registrasi. Kompetensinya TIDAK bisa
	// ditulis (belum ada baris karyawan untuk digantung), jadi barisnya
	// harus ditolak di sini alih-alih ditampilkan di preview lalu dibuang
	// diam-diam saat commit.
	pendingNIK := map[string]bool{}

	for _, r := range parsed.Employees {
		nik := strings.TrimSpace(r.Fields["nik"])
		name := internalpkg.UpperTrim(r.Fields["name"])

		if !internalpkg.IsValidNIK(nik) {
			addErr(r.Row, nik, name, "NIK wajib diisi dan hanya boleh angka")
			continue
		}
		if prev, dup := seenNIK[nik]; dup {
			addErr(r.Row, nik, name, fmt.Sprintf("NIK kembar dengan baris %d di berkas yang sama", prev))
			continue
		}
		seenNIK[nik] = r.Row
		if name == "" {
			addErr(r.Row, nik, "", "Nama wajib diisi")
			continue
		}

		prevEmp, isUpdate := existing[nik]
		// Baris update berangkat dari data yang tersimpan lalu ditimpa
		// kolom yang ADA di berkas: berkas yang hanya memuat kolom NIK dan
		// No. HP tidak boleh mengosongkan sisanya.
		emp := prevEmp
		if !isUpdate {
			emp = model.Employee{}
		}
		emp.NIK = nik
		emp.Name = name

		badDate := false
		set := func(field string, apply func(string)) {
			v, present := r.Fields[field]
			if !present {
				return
			}
			// Sel kosong = "tidak diubah". Mengosongkan nilai dilakukan
			// lewat form, bukan lewat berkas yang beredar — satu kolom
			// yang lupa diisi tidak boleh menghapus data HRD.
			if strings.TrimSpace(v) == "" {
				return
			}
			apply(strings.TrimSpace(v))
		}
		setDate := func(field, label string, apply func(string)) {
			set(field, func(v string) {
				norm, ok := export.NormalizeDate(v)
				if !ok {
					addErr(r.Row, nik, v, label+" tidak terbaca sebagai tanggal (pakai YYYY-MM-DD)")
					badDate = true
					return
				}
				apply(norm)
			})
		}

		set("dept", func(v string) { emp.Dept = internalpkg.UpperTrim(v) })
		set("pos", func(v string) { emp.Pos = internalpkg.UpperTrim(v) })
		set("company", func(v string) { emp.Company = v })
		set("equip", func(v string) { emp.Equip = v })
		set("simper", func(v string) { emp.Simper = v })
		set("license", func(v string) { emp.License = v })
		set("mcu", func(v string) { emp.MCU = v })
		set("blood", func(v string) { emp.Blood = strings.ToUpper(v) })
		set("bpjs", func(v string) { emp.BPJS = v })
		set("mess", func(v string) { emp.Mess = v })
		set("kamar", func(v string) { emp.Kamar = v })
		set("hp", func(v string) { emp.HP = v })
		set("emg", func(v string) { emp.Emergency = v })
		setDate("simperExp", "Simper Exp", func(v string) { emp.SimperExp = v })
		setDate("join", "Tgl Masuk", func(v string) { emp.Join = v })
		setDate("exp", "Tgl Exp", func(v string) { emp.Exp = v })

		set("status", func(v string) {
			st := strings.ToLower(v)
			if st != "aktif" && st != "cuti" && st != "nonaktif" {
				addErr(r.Row, nik, v, "Status harus aktif, cuti, atau nonaktif")
				badDate = true
				return
			}
			emp.Status = st
		})
		if emp.Status == "" {
			emp.Status = "aktif"
		}
		if badDate {
			continue
		}

		row := dto.EmployeeImportRow{
			Row:  r.Row,
			NIK:  nik,
			Name: emp.Name,
			Data: rowData(r.Fields),
		}

		// Departemen adalah daftar TERKONTROL: beda satu huruf memecah
		// filter dan opsi register, jadi yang tak dikenal ditahan alih-alih
		// dibuat. Untuk karyawan yang SUDAH ada ini error, bukan pending —
		// memindahkan karyawan aktif ke daftar pending akan menghilangkannya
		// dari roster dan alokasi.
		if s.settingsRepo != nil && !deptSet[emp.Dept] {
			if isUpdate {
				addErr(r.Row, nik, emp.Dept, "Departemen tidak dikenal — perbaiki ejaannya atau tambahkan lewat Pengaturan")
				continue
			}
			row.Kind = "pending"
			pendingNIK[nik] = true
			plan.writes = append(plan.writes, plannedWrite{
				kind: "pending", emp: emp, reason: "department not recognized",
			})
			pv.PendingCount++
			pv.Rows = append(pv.Rows, row)
			addWarn(r.Row, nik, emp.Dept,
				"Departemen tidak dikenal — baris masuk Pending Registrasi, bukan Data Karyawan",
				"Pending")
			continue
		}
		if s.settingsRepo != nil && emp.Pos != "" && !posSet[emp.Pos] && !posToCreate[emp.Pos] {
			posToCreate[emp.Pos] = true
			addWarn(r.Row, nik, emp.Pos, "Posisi belum terdaftar — akan ditambahkan otomatis ke daftar opsi", "Posisi baru")
		}

		fileNIK[nik] = true
		if !isUpdate {
			row.Kind = "new"
			pv.NewCount++
			plan.writes = append(plan.writes, plannedWrite{kind: "new", emp: emp})
		} else {
			row.Changes = diffEmployee(prevEmp, emp)
			if len(row.Changes) == 0 {
				row.Kind = "unchanged"
				pv.UnchangedCount++
				plan.writes = append(plan.writes, plannedWrite{kind: "unchanged", emp: emp})
			} else {
				row.Kind = "updated"
				pv.UpdatedCount++
				plan.writes = append(plan.writes, plannedWrite{kind: "updated", emp: emp})
			}
		}
		pv.Rows = append(pv.Rows, row)
	}

	for p := range posToCreate {
		plan.newPositions = append(plan.newPositions, p)
	}
	sort.Strings(plan.newPositions)
	pv.NewPositions = plan.newPositions

	// ── Sheet Kompetensi ──────────────────────────────────────────────
	seenKomp := map[string]int{}
	for _, k := range parsed.Competencies {
		nik := strings.TrimSpace(k.NIK)
		if !internalpkg.IsValidNIK(nik) {
			addErr(k.Row, nik, k.Cls, "NIK kompetensi wajib diisi dan hanya boleh angka")
			continue
		}
		if pendingNIK[nik] {
			addErr(k.Row, nik, k.Cls,
				"Karyawan ini ditahan ke Pending Registrasi karena departemennya tidak dikenal — kompetensinya belum bisa disimpan; perbaiki departemennya di sheet Karyawan")
			continue
		}
		_, inDB := existing[nik]
		if !inDB && !fileNIK[nik] {
			if seenNIK[nik] > 0 {
				// Barisnya ada di sheet Karyawan tapi ditolak di atas.
				addErr(k.Row, nik, k.Cls, "Baris karyawan untuk NIK ini bermasalah — perbaiki dulu di sheet Karyawan")
			} else {
				addErr(k.Row, nik, k.Cls, "NIK tidak ada di sheet Karyawan maupun di data karyawan")
			}
			continue
		}

		cls := strings.TrimSpace(k.Cls)
		if cls == "" {
			addErr(k.Row, nik, "", "Type EGI wajib diisi — lihat sheet Referensi")
			continue
		}
		canonCls, known := egiNames[strings.ToUpper(cls)]
		if !known {
			issue := "Type EGI tidak ada di master — kompetensi ini tidak akan pernah cocok saat alokasi otomatis"
			if near := nearestEGI(cls, egiNames); near != "" {
				issue += fmt.Sprintf(" (maksud Anda %q?)", near)
			}
			addErr(k.Row, nik, cls, issue)
			continue
		}
		if dupRow, dup := seenKomp[nik+"|"+canonCls]; dup {
			addErr(k.Row, nik, canonCls, fmt.Sprintf("Kompetensi kembar dengan baris %d", dupRow))
			continue
		}
		seenKomp[nik+"|"+canonCls] = k.Row

		exp, okDate := export.NormalizeDate(k.Exp)
		if !okDate {
			addErr(k.Row, nik, k.Exp,
				"Masa Berlaku wajib diisi dan harus tanggal (YYYY-MM-DD) — kompetensi tanpa masa berlaku ditolak database")
			continue
		}

		// Eq. Class mengikuti master: kolomnya boleh dikosongkan, dan bila
		// diisi berbeda dengan induk Type EGI-nya, master yang menang —
		// nilai yang tidak sinkron akan mengacaukan filter form karyawan.
		eq := egiEq[canonCls]
		if k.Eq != "" && k.Eq != eq {
			addWarn(k.Row, nik, canonCls,
				fmt.Sprintf("Eq. Class di berkas (%s) tidak cocok dengan master — dipakai %s", k.Eq, eqOrDash(eq)),
				"Dikoreksi")
		}

		kp := plan.komp[nik]
		if kp == nil {
			kp = &kompPlan{}
			plan.komp[nik] = kp
		}
		kp.comps = append(kp.comps, model.Competency{
			Class: canonCls, Eq: eq, Simper: strings.TrimSpace(k.Simper), Exp: exp,
		})
		kp.labels = append(kp.labels, fmt.Sprintf("%s · %s", canonCls, exp))
		pv.KompRowCount++
	}
	pv.KompEmpCount = len(plan.komp)
	for nik, kp := range plan.komp {
		if !sameCompetencies(existing[nik].Komp, kp.comps) {
			plan.kompChanged[nik] = true
		}
	}
	pv.KompChangedCount = len(plan.kompChanged)

	// Ringkasan kompetensi ditempel ke barisnya masing-masing supaya satu
	// tabel preview menjawab "apa yang terjadi pada karyawan ini".
	for i := range pv.Rows {
		if kp := plan.komp[pv.Rows[i].NIK]; kp != nil {
			pv.Rows[i].Komp = kp.labels
		}
	}

	pv.ErrorCount = len(pv.Errors)
	sortIssues(pv.Errors)
	sortIssues(pv.Warnings)
	return plan, nil
}

// egiTypeIndex memuat master Type EGI: peta nama kanonik → kode Eq. Class,
// dan peta nama KAPITAL → nama kanonik (agar ejaan berbeda kapitalisasi
// tetap diterima dan disimpan dalam bentuk kanoniknya).
func (s *EmployeeService) egiTypeIndex() (eq map[string]string, names map[string]string) {
	eq = map[string]string{}
	names = map[string]string{}
	if s.masterRepo == nil {
		return eq, names
	}
	raw, err := s.masterRepo.GetByCategory("egi")
	if err != nil {
		return eq, names
	}
	entries, ok := raw.([]model.MasterEGIType)
	if !ok {
		return eq, names
	}
	for _, e := range entries {
		if !e.Active {
			continue
		}
		n := strings.TrimSpace(e.Name)
		if n == "" {
			continue
		}
		eq[n] = strings.TrimSpace(e.EqClass)
		names[strings.ToUpper(n)] = n
	}
	return eq, names
}

// sameCompetencies membandingkan daftar kompetensi tersimpan dengan yang
// direncanakan berkas. Urutan baris di Excel tidak bermakna, jadi keduanya
// diurutkan dulu; tanggal dari DB datang sebagai RFC3339 penuh sehingga
// dipangkas agar "2027-03-01" tidak terbaca berbeda dari dirinya sendiri.
func sameCompetencies(before, after []model.Competency) bool {
	if len(before) != len(after) {
		return false
	}
	key := func(list []model.Competency) []string {
		out := make([]string, 0, len(list))
		for _, k := range list {
			out = append(out, strings.Join([]string{
				k.Class, k.Eq, firstTen(k.Exp), k.Simper,
			}, "|"))
		}
		sort.Strings(out)
		return out
	}
	b, a := key(before), key(after)
	for i := range b {
		if b[i] != a[i] {
			return false
		}
	}
	return true
}

// diffEmployee menyebut satu per satu kolom yang akan tertimpa.
func diffEmployee(before, after model.Employee) []dto.ImportChange {
	var out []dto.ImportChange
	for _, f := range importFieldLabels {
		from, to := f.get(before), f.get(after)
		if from != to {
			out = append(out, dto.ImportChange{Field: f.label, From: from, To: to})
		}
	}
	return out
}

// rowData menggabungkan nilai baris untuk kolom "Data" di preview.
func rowData(fields map[string]string) string {
	order := []string{"nik", "name", "dept", "pos", "status", "company",
		"equip", "simper", "simperExp", "license", "mcu", "blood", "bpjs",
		"mess", "kamar", "hp", "emg", "join", "exp"}
	var parts []string
	for _, k := range order {
		if v := strings.TrimSpace(fields[k]); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " - ")
}

func nikOrDash(nik string) string {
	if strings.TrimSpace(nik) == "" {
		return "—"
	}
	return nik
}

func eqOrDash(eq string) string {
	if eq == "" {
		return "(tanpa Eq. Class)"
	}
	return eq
}

func sortIssues(rows []dto.ImportIssue) {
	sort.SliceStable(rows, func(i, j int) bool {
		return len(rows[i].Row) < len(rows[j].Row) ||
			(len(rows[i].Row) == len(rows[j].Row) && rows[i].Row < rows[j].Row)
	})
}

// nearestEGI menebak Type EGI yang dimaksud saat ejaannya meleset —
// "PC200" untuk "PC 200", "HD785" untuk "HD 785 / 777". Hanya untuk pesan
// error; tidak pernah dipakai untuk diam-diam mengoreksi nilai.
func nearestEGI(input string, names map[string]string) string {
	want := squash(input)
	if want == "" {
		return ""
	}
	best, bestScore := "", 0
	for _, canonical := range names {
		got := squash(canonical)
		score := 0
		switch {
		case got == want:
			score = 100
		case strings.HasPrefix(got, want) || strings.HasPrefix(want, got):
			score = 60 + len(want)
		case strings.Contains(got, want) || strings.Contains(want, got):
			score = 30 + len(want)
		}
		if score > bestScore {
			best, bestScore = canonical, score
		}
	}
	if bestScore == 0 {
		return ""
	}
	return best
}

// squash membuang spasi dan tanda baca agar "HD 785 / 777" dan "HD785/777"
// dianggap ejaan yang sama.
func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EmployeeImportTemplate menghasilkan berkas template kosong, lengkap
// dengan sheet Referensi berisi nilai yang sah SAAT INI (Type EGI per
// Eq. Class, Departemen, Posisi). Template dibuat ulang tiap unduh, bukan
// berkas statis: master yang bertambah harus langsung muncul di sana.
func (s *EmployeeService) EmployeeImportTemplate() ([]byte, error) {
	var egi []export.EGIRef
	var eqClasses [][2]string

	if s.masterRepo != nil {
		if raw, err := s.masterRepo.GetByCategory("egi"); err == nil {
			if entries, ok := raw.([]model.MasterEGIType); ok {
				for _, e := range entries {
					if e.Active && strings.TrimSpace(e.Name) != "" {
						egi = append(egi, export.EGIRef{
							Type:    strings.TrimSpace(e.Name),
							EqClass: strings.TrimSpace(e.EqClass),
						})
					}
				}
			}
		}
		if raw, err := s.masterRepo.GetByCategory("eqclass"); err == nil {
			if entries, ok := raw.([]model.MasterEqClass); ok {
				for _, e := range entries {
					if e.Active {
						eqClasses = append(eqClasses, [2]string{
							strings.TrimSpace(e.Name), strings.TrimSpace(e.Description),
						})
					}
				}
			}
		}
	}

	depts := s.authOptionNames("department")
	positions := s.authOptionNames("position")
	return export.GenerateEmployeeImportTemplate(egi, eqClasses, depts, positions)
}

// authOptionNames memulangkan daftar resmi Posisi/Departemen berurut.
func (s *EmployeeService) authOptionNames(kind string) []string {
	var out []string
	for name := range s.authOptionSet(kind) {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
