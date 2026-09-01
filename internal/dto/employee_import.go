package dto

// Kontrak impor Excel Data Karyawan + Kompetensi Alat Berat.
//
// Dua langkah, mengikuti pola unggah Roster yang sudah ada: PREVIEW
// memulangkan apa yang AKAN terjadi tanpa menulis apa pun, COMMIT
// mem-parse ulang berkasnya (tidak memercayai preview yang dikirim balik
// klien) lalu menulis. Berkas yang masih punya error tidak bisa di-commit.

// ImportIssue — satu temuan pada satu baris berkas. Bentuknya sengaja sama
// dengan ApiRosterError di frontend supaya kedua layar impor memakai satu
// tabel hasil yang sama.
type ImportIssue struct {
	Row string `json:"row"`
	// NIK baris bersangkutan; untuk baris kompetensi tanpa NIK berisi "—".
	NIK string `json:"nik"`
	// Nilai yang jadi pokok masalah (nama karyawan, Type EGI, tanggal).
	Emp   string `json:"emp"`
	Issue string `json:"issue"`
	// danger = memblokir commit; warning = tetap bisa di-commit.
	BadgeVariant string `json:"badgeVariant"`
	Badge        string `json:"badge"`
}

// ImportChange — satu kolom yang akan ditimpa oleh baris berjenis
// "updated". Disebut satu per satu supaya nilai yang pernah diperbaiki
// manual tidak hilang diam-diam lewat unggah ulang.
type ImportChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// EmployeeImportRow — satu baris sheet "Karyawan" beserta rencananya.
type EmployeeImportRow struct {
	// Nomor baris Excel sebagaimana dilihat admin (1-based).
	Row int `json:"row"`
	// new      — karyawan baru
	// updated  — NIK sudah ada, ada kolom yang berubah
	// unchanged— NIK sudah ada dan seluruh kolom sama
	// pending  — departemennya tidak dikenal; masuk Pending Registrasi,
	//            bukan tabel karyawan (perilaku impor yang sudah berlaku)
	Kind string `json:"kind"`
	NIK  string `json:"nik"`
	Name string `json:"name"`
	// Seluruh nilai baris digabung " - " — supaya preview bisa dicocokkan
	// dengan berkasnya tanpa membuka Excel.
	Data string `json:"data"`
	// Ringkasan kompetensi yang akan DIPASANG untuk NIK ini, mis.
	// "HD 785 / 777 · 2027-03-01". Kosong berarti sheet Kompetensi tidak
	// menyebut NIK ini sama sekali — kompetensi lamanya tidak disentuh.
	Komp    []string       `json:"komp"`
	Changes []ImportChange `json:"changes"`
}

// EmployeeImportPreview — hasil langkah pertama.
type EmployeeImportPreview struct {
	FileName       string `json:"fileName"`
	NewCount       int    `json:"newCount"`
	UpdatedCount   int    `json:"updatedCount"`
	UnchangedCount int    `json:"unchangedCount"`
	PendingCount   int    `json:"pendingCount"`
	ErrorCount     int    `json:"errorCount"`
	// Jumlah baris sheet Kompetensi yang sah, dan jumlah karyawan yang
	// kompetensinya akan diganti.
	KompRowCount int `json:"kompRowCount"`
	KompEmpCount int `json:"kompEmpCount"`
	// Karyawan yang kompetensinya BENAR-BENAR berubah. Inilah yang membuat
	// berkas "data karyawan sudah sama, hanya SIMPER-nya yang diisi" tetap
	// punya sesuatu untuk ditulis — tanpa ini tombol Import mati padahal
	// ada pekerjaan.
	KompChangedCount int `json:"kompChangedCount"`
	// KompSheetFound=false → berkas tanpa sheet Kompetensi; impor hanya
	// menyentuh data karyawan dan SIMPER yang sudah ada dibiarkan.
	KompSheetFound bool                `json:"kompSheetFound"`
	Rows           []EmployeeImportRow `json:"rows"`
	Errors         []ImportIssue       `json:"errors"`
	Warnings       []ImportIssue       `json:"warnings"`
	// Posisi yang belum ada di daftar opsi dan akan dibuat otomatis saat
	// commit (aturan impor yang sudah berlaku untuk kolom Posisi).
	NewPositions []string `json:"newPositions"`
}

// EmployeeImportResult — hasil langkah kedua.
type EmployeeImportResult struct {
	Created          int `json:"created"`
	Updated          int `json:"updated"`
	Unchanged        int `json:"unchanged"`
	Pending          int `json:"pending"`
	KompUpdated      int `json:"kompUpdated"`
	PositionsCreated int `json:"positionsCreated"`
}
