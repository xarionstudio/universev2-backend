package service

import "testing"

// Test helper murni tanpa DB — test suite di tests/ butuh cgo (sqlite) yang
// tidak selalu tersedia, jadi logika parsing diuji langsung di sini.
func TestDefaultRoleIDFromRules(t *testing.T) {
	cases := []struct {
		name      string
		rulesJSON string
		want      string
	}{
		{"string valid", `{"defaultRoleId":"4"}`, "4"},
		{"string dengan spasi dirapikan", `{"defaultRoleId":" 5 "}`, "5"},
		{"angka via endpoint business-rules generik", `{"defaultRoleId":4}`, "4"},
		{"key lain ikut tersimpan", `{"other":true,"defaultRoleId":"2"}`, "2"},
		{"field kosong", `{"defaultRoleId":""}`, ""},
		{"field tidak ada", `{"other":true}`, ""},
		{"json rusak", `{defaultRoleId:`, ""},
		{"json kosong", ``, ""},
		{"angka pecahan ditolak", `{"defaultRoleId":3.5}`, ""},
		{"angka negatif ditolak", `{"defaultRoleId":-3}`, ""},
		{"tipe lain ditolak", `{"defaultRoleId":true}`, ""},
	}
	for _, tc := range cases {
		if got := defaultRoleIDFromRules(tc.rulesJSON); got != tc.want {
			t.Errorf("%s: defaultRoleIDFromRules(%q) = %q, want %q",
				tc.name, tc.rulesJSON, got, tc.want)
		}
	}
}
