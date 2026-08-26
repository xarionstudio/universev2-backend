package repository

// Unit test murni untuk logika FIRST/LAST pencatatan scan fingerprint
// (applyScanFirstLast). Tidak butuh database: seluruh keputusan sudah
// diekstrak ke fungsi murni di attendance_repo.go.

import (
	"testing"
)

type scanInput struct {
	clock   string
	machine string
}

// foldScans memproses daftar scan secara berurutan ke sebuah state.
func foldScans(st scanState, scans []scanInput) scanState {
	for _, s := range scans {
		st, _ = applyScanFirstLast(st, s.clock, s.machine)
	}
	return st
}

// permutations menghasilkan semua permutasi dari scans (untuk uji out-of-order).
func permutations(scans []scanInput) [][]scanInput {
	var result [][]scanInput
	var recurse func(cur, rest []scanInput)
	recurse = func(cur, rest []scanInput) {
		if len(rest) == 0 {
			cp := make([]scanInput, len(cur))
			copy(cp, cur)
			result = append(result, cp)
			return
		}
		for i := range rest {
			next := make([]scanInput, 0, len(rest)-1)
			next = append(next, rest[:i]...)
			next = append(next, rest[i+1:]...)
			recurse(append(cur, rest[i]), next)
		}
	}
	recurse(nil, scans)
	return result
}

// Satu scan saja: In terisi, Out KOSONG (satu scan belum berarti pulang),
// status hadir, kode shift D/N terderivasi dari jam scan.
func TestApplyScanFirstLast_SatuScanOutKosong(t *testing.T) {
	st, changed := applyScanFirstLast(scanState{}, "07:12", "M1")
	if !changed {
		t.Fatal("scan pertama harus mengubah state")
	}
	if st.In != "07:12" || st.InM != "M1" {
		t.Fatalf("In = %q (%q), harusnya 07:12 (M1)", st.In, st.InM)
	}
	if st.Out != "" || st.OutM != "" {
		t.Fatalf("Out harus kosong setelah satu scan, dapat %q (%q)", st.Out, st.OutM)
	}
	if st.St != "hadir" {
		t.Fatalf("status = %q, harusnya hadir", st.St)
	}
	if st.Code != "D" {
		t.Fatalf("kode shift = %q, harusnya D untuk jam 07:12", st.Code)
	}

	// Scan malam -> shift N.
	stN, _ := applyScanFirstLast(scanState{}, "19:05", "M1")
	if stN.Code != "N" {
		t.Fatalf("kode shift = %q, harusnya N untuk jam 19:05", stN.Code)
	}
}

// Dua scan berbeda: In = paling awal, Out = paling akhir, mesin ikut jamnya —
// diuji dalam dua urutan kedatangan.
func TestApplyScanFirstLast_DuaScan(t *testing.T) {
	urutan := map[string][]scanInput{
		"berurutan":    {{"07:00", "M1"}, {"17:30", "M2"}},
		"out-of-order": {{"17:30", "M2"}, {"07:00", "M1"}},
	}
	for nama, scans := range urutan {
		st := foldScans(scanState{}, scans)
		if st.In != "07:00" || st.InM != "M1" {
			t.Errorf("[%s] In = %q (%q), harusnya 07:00 (M1)", nama, st.In, st.InM)
		}
		if st.Out != "17:30" || st.OutM != "M2" {
			t.Errorf("[%s] Out = %q (%q), harusnya 17:30 (M2)", nama, st.Out, st.OutM)
		}
		if st.St != "hadir" {
			t.Errorf("[%s] status = %q, harusnya hadir", nama, st.St)
		}
	}
}

// Idempoten penuh: memproses ulang seluruh batch yang sama tidak mengubah
// apa pun, dan setiap scan ulangan melapor changed=false.
func TestApplyScanFirstLast_Idempoten(t *testing.T) {
	batch := []scanInput{
		{"06:58", "M1"},
		{"12:01", "M1"},
		{"17:33", "M2"},
	}
	sekali := foldScans(scanState{}, batch)

	dua := sekali
	for _, s := range batch {
		var changed bool
		dua, changed = applyScanFirstLast(dua, s.clock, s.machine)
		if changed {
			t.Errorf("replay scan %s dilaporkan mengubah state", s.clock)
		}
	}
	if dua != sekali {
		t.Fatalf("state berubah setelah replay: %+v -> %+v", sekali, dua)
	}
}

// Out-of-order: semua permutasi kedatangan menghasilkan state akhir yang sama
// dengan In = scan paling awal dan Out = scan paling akhir.
func TestApplyScanFirstLast_OutOfOrder(t *testing.T) {
	batch := []scanInput{
		{"05:45", "M1"},
		{"09:10", "M2"},
		{"13:20", "M1"},
		{"18:05", "M3"},
	}
	for i, perm := range permutations(batch) {
		st := foldScans(scanState{}, perm)
		if st.In != "05:45" || st.InM != "M1" {
			t.Errorf("permutasi %d %v: In = %q (%q), harusnya 05:45 (M1)", i, perm, st.In, st.InM)
		}
		if st.Out != "18:05" || st.OutM != "M3" {
			t.Errorf("permutasi %d %v: Out = %q (%q), harusnya 18:05 (M3)", i, perm, st.Out, st.OutM)
		}
	}
}

// Scan di tengah hari tidak menggeser In/Out yang sudah lebih ekstrem.
func TestApplyScanFirstLast_ScanTengahHariNoOp(t *testing.T) {
	awal := scanState{Code: "D", In: "07:00", InM: "M1", Out: "17:00", OutM: "M2", St: "hadir"}
	st, changed := applyScanFirstLast(awal, "12:30", "M3")
	if changed {
		t.Fatal("scan tengah hari dilaporkan mengubah state")
	}
	if st != awal {
		t.Fatalf("state berubah: %+v -> %+v", awal, st)
	}
}

// Scan yang menitnya sama dengan In atau Out = scan yang sama datang lagi -> no-op.
func TestApplyScanFirstLast_MenitSamaNoOp(t *testing.T) {
	awal := scanState{Code: "D", In: "07:00", InM: "M1", Out: "17:00", OutM: "M2", St: "hadir"}
	for _, jam := range []string{"07:00", "17:00"} {
		st, changed := applyScanFirstLast(awal, jam, "M9")
		if changed || st != awal {
			t.Errorf("scan ulangan %s harus no-op, dapat changed=%v state=%+v", jam, changed, st)
		}
	}

	// Juga saat Out masih kosong.
	tanpaOut := scanState{Code: "D", In: "07:00", InM: "M1", St: "hadir"}
	st, changed := applyScanFirstLast(tanpaOut, "07:00", "M9")
	if changed || st != tanpaOut {
		t.Errorf("scan ulangan 07:00 (Out kosong) harus no-op, dapat changed=%v state=%+v", changed, st)
	}
}

// Scan lebih awal dari In yang ada saat Out kosong: In lama dipromosikan
// menjadi Out (sudah ada dua scan berbeda), mesin ikut berpindah.
func TestApplyScanFirstLast_ScanLebihAwalPromosiInLama(t *testing.T) {
	awal := scanState{Code: "D", In: "08:00", InM: "M2", St: "hadir"}
	st, changed := applyScanFirstLast(awal, "07:00", "M1")
	if !changed {
		t.Fatal("scan lebih awal harus mengubah state")
	}
	if st.In != "07:00" || st.InM != "M1" {
		t.Fatalf("In = %q (%q), harusnya 07:00 (M1)", st.In, st.InM)
	}
	if st.Out != "08:00" || st.OutM != "M2" {
		t.Fatalf("Out = %q (%q), harusnya 08:00 (M2, In lama)", st.Out, st.OutM)
	}
}

// Scan lebih awal dari In saat Out sudah terisi: hanya In yang bergeser.
func TestApplyScanFirstLast_ScanLebihAwalOutTetap(t *testing.T) {
	awal := scanState{Code: "D", In: "08:00", InM: "M2", Out: "17:00", OutM: "M3", St: "hadir"}
	st, _ := applyScanFirstLast(awal, "06:30", "M1")
	if st.In != "06:30" || st.InM != "M1" {
		t.Fatalf("In = %q (%q), harusnya 06:30 (M1)", st.In, st.InM)
	}
	if st.Out != "17:00" || st.OutM != "M3" {
		t.Fatalf("Out tidak boleh berubah, dapat %q (%q)", st.Out, st.OutM)
	}
}

// Baris "belum" hasil sync papan absen (In/Out kosong tapi baris sudah ada):
// scan pertama mengisi In dan menaikkan status menjadi hadir.
func TestApplyScanFirstLast_BarisBelumDariRoster(t *testing.T) {
	awal := scanState{Code: "R", St: "belum"}
	st, _ := applyScanFirstLast(awal, "06:55", "M1")
	if st.In != "06:55" || st.Out != "" {
		t.Fatalf("In/Out = %q/%q, harusnya 06:55/kosong", st.In, st.Out)
	}
	if st.St != "hadir" {
		t.Fatalf("status = %q, harusnya hadir", st.St)
	}
	if st.Code != "R" {
		t.Fatalf("kode roster R tidak boleh ditimpa, dapat %q", st.Code)
	}
}

// Data lama: hanya Out yang terisi (checkout manual tanpa checkin). Scan baru
// + Out lama = dua scan; yang lebih awal jadi In, yang lebih akhir jadi Out.
func TestApplyScanFirstLast_HanyaOutTerisi(t *testing.T) {
	// Scan lebih awal dari Out lama -> jadi In, Out tetap.
	awal := scanState{Code: "D", Out: "17:00", OutM: "M2", St: "hadir"}
	st, _ := applyScanFirstLast(awal, "07:00", "M1")
	if st.In != "07:00" || st.InM != "M1" || st.Out != "17:00" || st.OutM != "M2" {
		t.Fatalf("state = %+v, harusnya In 07:00 (M1), Out 17:00 (M2)", st)
	}

	// Scan lebih akhir dari Out lama -> Out lama turun jadi In.
	st2, _ := applyScanFirstLast(awal, "21:00", "M3")
	if st2.In != "17:00" || st2.InM != "M2" || st2.Out != "21:00" || st2.OutM != "M3" {
		t.Fatalf("state = %+v, harusnya In 17:00 (M2), Out 21:00 (M3)", st2)
	}
}

// Kode shift D/N ikut scan paling awal dan tidak tergantung urutan kedatangan:
// baris yang terlanjur dibuat dari scan malam (N) terkoreksi menjadi D saat
// scan pagi yang lebih awal datang belakangan.
func TestApplyScanFirstLast_KodeShiftIkutScanPalingAwal(t *testing.T) {
	// Out-of-order: 19:00 dulu (N), lalu 07:00.
	st := foldScans(scanState{}, []scanInput{{"19:00", "M1"}, {"07:00", "M1"}})
	if st.Code != "D" {
		t.Fatalf("kode shift = %q, harusnya D (scan paling awal 07:00)", st.Code)
	}
	// Berurutan: hasil sama.
	st2 := foldScans(scanState{}, []scanInput{{"07:00", "M1"}, {"19:00", "M1"}})
	if st2.Code != "D" {
		t.Fatalf("kode shift = %q, harusnya D", st2.Code)
	}
	if st.In != st2.In || st.Out != st2.Out || st.Code != st2.Code {
		t.Fatalf("hasil out-of-order %+v != berurutan %+v", st, st2)
	}
}

// deriveShiftCodeForClock harus konsisten dengan aturan 04:00-17:59 = D.
func TestDeriveShiftCodeForClock(t *testing.T) {
	kasus := map[string]string{
		"04:00": "D",
		"17:59": "D",
		"18:00": "N",
		"03:59": "N",
		"00:15": "N",
	}
	for jam, mau := range kasus {
		if dapat := deriveShiftCodeForClock(jam); dapat != mau {
			t.Errorf("deriveShiftCodeForClock(%q) = %q, harusnya %q", jam, dapat, mau)
		}
	}
}
