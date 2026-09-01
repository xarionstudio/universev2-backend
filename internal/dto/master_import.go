package dto

// Kontrak impor Excel Master Data (Eq. Class & Type EGI).
//
// Dua langkah seperti impor karyawan, dan memakai ImportIssue/ImportChange
// yang sama supaya kedua layar impor merender satu bentuk tabel hasil.

// MasterImportRow — satu baris berkas beserta rencananya.
type MasterImportRow struct {
	Row int `json:"row"`
	// new | updated | unchanged
	Kind string `json:"kind"`
	// Kunci baris: Kode (Eq. Class) atau Type EGI.
	Name string `json:"name"`
	// Keterangan (Eq. Class) atau kode Eq. Class induk (Type EGI).
	Extra string `json:"extra"`
	// Seluruh nilai baris digabung " - ".
	Data    string         `json:"data"`
	Changes []ImportChange `json:"changes"`
}

// MasterImportPreview — hasil langkah pertama.
type MasterImportPreview struct {
	FileName string `json:"fileName"`
	Category string `json:"category"`
	// Label kategori untuk judul layar ("Eq. Class" / "Type EGI").
	CategoryLabel  string            `json:"categoryLabel"`
	NewCount       int               `json:"newCount"`
	UpdatedCount   int               `json:"updatedCount"`
	UnchangedCount int               `json:"unchangedCount"`
	ErrorCount     int               `json:"errorCount"`
	Rows           []MasterImportRow `json:"rows"`
	Errors         []ImportIssue     `json:"errors"`
	Warnings       []ImportIssue     `json:"warnings"`
}

// MasterImportResult — hasil langkah kedua.
type MasterImportResult struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
}
