package repository

// Unit test murni untuk typeiEgi — pemeta model unit ke Type EGI yang dipakai
// AutoAllocate saat mencocokkan kompetensi SIMPER operator.
//
// Sejak form Database Unit menyimpan Type EGI langsung ke kolom `egi`
// (29 Agu 2026), pemeta ini WAJIB idempoten: tanpa guard, nilai kanonik
// seperti "GRADER" jatuh ke fallback "SPARE" dan unitnya tidak pernah
// mendapat operator.

import "testing"

func TestTypeiEgiIdempotent(t *testing.T) {
	// Setiap Type EGI kanonik harus memetakan ke dirinya sendiri.
	for tegi := range egiTypeSet {
		if got := typeiEgi(tegi); got != tegi {
			t.Errorf("typeiEgi(%q) = %q, ingin %q (tidak idempoten)", tegi, got, tegi)
		}
	}
}

func TestTypeiEgiLegacyModels(t *testing.T) {
	// Baris lama masih menyimpan model mentah — heuristiknya harus utuh.
	cases := map[string]string{
		"DT777":                                 "HD 785 / 777",
		"DM30IISP":                              "DRILL",
		"CT K460 6x6":                           "SUPPORT TRUCK",
		"MITSUBISHI TRITON 2.5L SC HDX-L (4X4)": "LIGHT VEHICLE",
		"SYZ320C-8W(R)":                         "SANY SYZ 440",
		"":                                      "SPARE",
	}
	for egi, want := range cases {
		if got := typeiEgi(egi); got != want {
			t.Errorf("typeiEgi(%q) = %q, ingin %q", egi, got, want)
		}
	}
}

func TestTypeiEgiCaseAndSpace(t *testing.T) {
	// Nilai dari form/impor bisa membawa spasi atau huruf kecil.
	if got := typeiEgi("  grader  "); got != "GRADER" {
		t.Errorf("typeiEgi(\"  grader  \") = %q, ingin GRADER", got)
	}
}
