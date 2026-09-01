package repository

// Unit test murni untuk mesin scan sadar-shift (applyScanShiftAware,
// attributeScan, invalidShiftTimes). Tidak butuh database: seluruh keputusan
// jendela shift diekstrak ke fungsi murni di attendance_repo.go.
//
// Aturan (1 Sep 2026):
//   D: check-in 04:00.. (terlambat > 06:00, dinilai isLateShift), scan
//      [04:00,18:00) = kandidat check-in FIRST; checkout minimal 18:00, LAST.
//   N: check-in mulai 16:00 (terlambat > 18:00); checkout minimal 06:00 hari
//      berikutnya — scan pagi [06:00,16:00) digiring attributeScan ke kemarin.

import (
	"testing"
)

type scanInput struct {
	clock   string
	machine string
}

// foldScans memproses daftar scan berurutan ke sebuah state (baris hari ini).
func foldScans(st scanState, rosterCode string, scans []scanInput) scanState {
	for _, s := range scans {
		st, _ = applyScanShiftAware(st, rosterCode, s.clock, s.machine, false)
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

// Shift D: 03:30 di luar jendela; 04:18 check-in; 12:00 & 17:16 scan tengah
// hari (BUKAN checkout — minimal 18:00); 18:05 lalu 19:02 checkout LAST.
// Hasil sama untuk semua urutan kedatangan.
func TestDayShiftWindows(t *testing.T) {
	scans := []scanInput{
		{"03:30", "M0"}, {"04:18", "M1"}, {"12:00", "M2"},
		{"17:16", "M3"}, {"18:05", "M4"}, {"19:02", "M5"},
	}
	for i, perm := range permutations(scans) {
		st := foldScans(scanState{}, "D", perm)
		if st.In != "04:18" || st.InM != "M1" {
			t.Fatalf("perm %d: In = %q (%q), harusnya 04:18 (M1)", i, st.In, st.InM)
		}
		if st.Out != "19:02" || st.OutM != "M5" {
			t.Fatalf("perm %d: Out = %q (%q), harusnya 19:02 (M5)", i, st.Out, st.OutM)
		}
		if st.St != "hadir" {
			t.Fatalf("perm %d: St = %q, harusnya hadir", i, st.St)
		}
	}
}

// Scan 17:16 SENDIRIAN pada shift D = check-in (dalam jendela [04:00,18:00)),
// Out tetap kosong — persis kasus salah-checkout 17:16 yang memicu aturan ini.
func TestDayShiftScanSoreBukanCheckout(t *testing.T) {
	st := foldScans(scanState{In: "04:18", InM: "M1", Code: "D", St: "hadir"},
		"D", []scanInput{{"17:16", "M3"}})
	if st.Out != "" {
		t.Fatalf("17:16 tidak boleh jadi checkout shift D, dapat Out=%q", st.Out)
	}
}

// Shift N: 15:30 di luar jendela check-in; In = scan paling awal >= 16:00;
// scan larut malam bukan checkout (checkout N ada di jalur nightCheckout).
func TestNightShiftCheckinWindow(t *testing.T) {
	scans := []scanInput{{"15:30", "M0"}, {"17:50", "M1"}, {"23:10", "M2"}}
	for i, perm := range permutations(scans) {
		st := foldScans(scanState{}, "N", perm)
		if st.In != "17:50" || st.InM != "M1" {
			t.Fatalf("perm %d: In = %q, harusnya 17:50", i, st.In)
		}
		if st.Out != "" {
			t.Fatalf("perm %d: Out harus kosong (checkout N lewat hari berikutnya), dapat %q", i, st.Out)
		}
	}
}

// Checkout N pagi hari berikutnya: EARLIEST menang — pekerja badge sekali
// saat pulang; scan sore (datang awal untuk shift N berikutnya) yang ikut
// tergiring ke jendela ini tidak boleh menimpa checkout sah.
func TestNightCheckoutFold(t *testing.T) {
	st := scanState{Code: "N", In: "17:50", InM: "M1", St: "hadir"}
	st, changed := applyScanShiftAware(st, "N", "06:12", "M2", true)
	if !changed || st.Out != "06:12" {
		t.Fatalf("Out = %q, harusnya 06:12", st.Out)
	}
	st, _ = applyScanShiftAware(st, "N", "06:50", "M3", true)
	if st.Out != "06:12" || st.OutM != "M2" {
		t.Fatalf("Out = %q (%q), harusnya tetap 06:12 (M2) — earliest menang", st.Out, st.OutM)
	}
	// scan 15:30 (kedatangan awal shift berikutnya) juga tidak menimpa
	st, _ = applyScanShiftAware(st, "N", "15:30", "M4", true)
	if st.Out != "06:12" {
		t.Fatalf("scan 15:30 menimpa checkout, Out = %q", st.Out)
	}
	// replay scan yang sama = no-op (idempoten)
	if _, changed := applyScanShiftAware(st, "N", "06:12", "M2", true); changed {
		t.Fatal("replay scan checkout yang sama harus no-op")
	}
	if st.In != "17:50" {
		t.Fatalf("In tidak boleh tersentuh checkout, dapat %q", st.In)
	}
}

// attributeScan: scan pagi milik checkout N kemarin HANYA di [06:00,16:00)
// dan hanya bila kemarin memang N.
func TestAttributeScan(t *testing.T) {
	cases := []struct {
		clock, yest string
		want        int
	}{
		{"06:00", "N", -1},
		{"07:00", "N", -1},
		{"15:59", "N", -1},
		{"16:00", "N", 0},  // sudah jendela check-in N hari ini
		{"05:59", "N", 0},  // sebelum minimal 06:00 — bukan checkout
		{"07:00", "D", 0},  // kemarin bukan N
		{"07:00", "", 0},   // tidak ber-roster kemarin
		{"05:00", "N", 0},  // subuh: jatuh ke aturan hari ini (D: check-in sah)
	}
	for _, c := range cases {
		if got := attributeScan(c.clock, c.yest); got != c.want {
			t.Errorf("attributeScan(%q, %q) = %d, ingin %d", c.clock, c.yest, got, c.want)
		}
	}
}

// Tanpa roster: lipatan FIRST/LAST lama — bebas urutan penuh, kode D/N
// diderivasi ulang dari In paling awal (regresi review 1 Sep: kode "lengket"
// pada scan pertama yang diproses menciptakan baris N phantom permanen).
func TestTanpaRosterFirstLast(t *testing.T) {
	scans := []scanInput{{"06:15", "M1"}, {"18:05", "M2"}}
	for i, perm := range permutations(scans) {
		st := scanState{}
		for _, s := range perm {
			st, _ = applyScanFirstLast(st, s.clock, s.machine)
		}
		if st.Code != "D" || st.In != "06:15" || st.Out != "18:05" {
			t.Fatalf("perm %d: Code=%q In=%q Out=%q, harusnya D/06:15/18:05",
				i, st.Code, st.In, st.Out)
		}
	}

	st, _ := applyScanFirstLast(scanState{}, "07:12", "M1")
	if st.Code != "D" || st.In != "07:12" || st.Out != "" {
		t.Fatalf("derive D: dapat Code=%q In=%q Out=%q", st.Code, st.In, st.Out)
	}
	stN, _ := applyScanFirstLast(scanState{}, "19:05", "M1")
	if stN.Code != "N" || stN.In != "19:05" {
		t.Fatalf("derive N: dapat Code=%q In=%q", stN.Code, stN.In)
	}
}

// invalidShiftTimes: batas-batas jendela persis.
func TestInvalidShiftTimes(t *testing.T) {
	cases := []struct {
		code, in, out  string
		badIn, badOut  bool
	}{
		{"D", "04:00", "18:00", false, false}, // batas bawah sah
		{"D", "03:59", "", true, false},
		{"D", "18:00", "", true, false}, // In >= 18:00 mustahil untuk D
		{"D", "06:30", "17:16", false, true}, // checkout < 18:00 = warisan lama
		{"D", "", "19:00", false, false},
		{"N", "16:00", "06:00", false, false},
		{"N", "15:59", "", true, false},
		{"N", "", "05:59", false, true},  // checkout N < 06:00
		{"N", "", "16:00", false, true},  // sudah jendela check-in berikutnya
		{"R", "05:00", "18:30", false, false}, // day-family selain D ikut aturan D
	}
	for _, c := range cases {
		bi, bo := invalidShiftTimes(c.code, c.in, c.out)
		if bi != c.badIn || bo != c.badOut {
			t.Errorf("invalidShiftTimes(%q,%q,%q) = (%v,%v), ingin (%v,%v)",
				c.code, c.in, c.out, bi, bo, c.badIn, c.badOut)
		}
	}
}
