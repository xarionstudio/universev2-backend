package export

import "testing"

// Kolom penanda contoh tidak boleh bertabrakan dengan kolom data.
// Sheet Eq. Class punya "Keterangan" yang sungguhan; ketika kolom penanda
// juga bernama itu, keduanya memetakan ke field yang sama dan nilainya
// saling menimpa mengikuti urutan iterasi map yang acak.
func TestEqClassDescriptionSurvivesNoteColumn(t *testing.T) {
	rows := [][]string{
		{"Kode", "Keterangan", "Aktif", ExampleNoteHeader},
		{"HD", "Heavy Dump Truck", "Ya", "catatan admin"},
	}
	data := buildWorkbook(t, map[string][][]string{SheetEqClass: rows})
	// Diulang: bug urutan-map tidak muncul di percobaan pertama.
	for i := 0; i < 50; i++ {
		got, err := ParseMasterImportFile("eqclass", data)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("rows = %d, mau 1", len(got))
		}
		if got[0].Extra != "Heavy Dump Truck" {
			t.Fatalf("percobaan %d: Keterangan = %q — tertimpa kolom penanda", i, got[0].Extra)
		}
	}
}

// Kolom kembar yang sah-sah saja diketik admin (mis. dua kolom "Aktif"):
// yang menang harus yang PALING KIRI, bukan yang kebetulan terakhir
// dikunjungi map.
func TestMasterHeaderPrefersLeftmostDuplicateColumn(t *testing.T) {
	rows := [][]string{
		{"Kode", "Keterangan", "Deskripsi"},
		{"HD", "yang benar", "yang kedua"},
	}
	data := buildWorkbook(t, map[string][][]string{SheetEqClass: rows})
	for i := 0; i < 50; i++ {
		got, err := ParseMasterImportFile("eqclass", data)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if got[0].Extra != "yang benar" {
			t.Fatalf("percobaan %d: Extra = %q, mau kolom paling kiri", i, got[0].Extra)
		}
	}
}

func TestParseActiveCell(t *testing.T) {
	// Importir lama hanya menerima "true" harfiah, sehingga admin yang
	// menulis "Ya" mendapat entri NONAKTIF tanpa satu pun pesan.
	for _, in := range []string{"Ya", "ya", "AKTIF", "true", "1"} {
		if active, ok := ParseActiveCell(in); !active || !ok {
			t.Errorf("ParseActiveCell(%q) = %v,%v — mau true,true", in, active, ok)
		}
	}
	for _, in := range []string{"Tidak", "nonaktif", "false", "0"} {
		if active, ok := ParseActiveCell(in); active || !ok {
			t.Errorf("ParseActiveCell(%q) = %v,%v — mau false,true", in, active, ok)
		}
	}
	// Kosong = default aktif, tapi TIDAK eksplisit; nilai ngawur ditolak
	// pemanggil lewat ok=false alih-alih diam-diam jadi nonaktif.
	if active, ok := ParseActiveCell(""); !active || ok {
		t.Errorf(`ParseActiveCell("") = %v,%v — mau true,false`, active, ok)
	}
	if _, ok := ParseActiveCell("mungkin"); ok {
		t.Error(`ParseActiveCell("mungkin") = ok — nilai ngawur harus ditolak`)
	}
}
