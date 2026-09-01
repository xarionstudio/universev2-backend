package model

import "time"

// Competency: satu baris per Type EGI yang boleh dioperasikan.
// Class (class_name) = Type EGI — kolom ini yang dicocokkan matcher
// auto-alokasi, JANGAN diisi kode Eq. Class. Eq (eq_class, revisi 1 Sep 2026)
// = kode Eq. Class master ("Pilih Kompetensi" di form); Simper = nomor/kelas
// SIMPER warisan, tidak lagi diisi form tapi tetap dipertahankan.
type Competency struct {
	ID         uint   `json:"-" gorm:"primaryKey;autoIncrement"`
	EmployeeID uint   `json:"-" gorm:"column:employee_id"`
	Class      string `json:"cls" gorm:"column:class_name"`
	Eq         string `json:"eq" gorm:"column:eq_class"`
	Simper     string `json:"simper" gorm:"column:simper_no"`
	Exp        string `json:"exp" gorm:"column:expiry_date"`
}

func (Competency) TableName() string { return "employee_competencies" }

type Employee struct {
	ID        uint         `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	NIK       string       `json:"nik" gorm:"column:nik;uniqueIndex"`
	Name      string       `json:"name" gorm:"column:name"`
	Dept      string       `json:"dept" gorm:"column:dept"`
	Pos       string       `json:"pos" gorm:"column:pos"`
	Simper    string       `json:"simper" gorm:"column:simper"`
	SimperExp string       `json:"simperExp" gorm:"column:simper_exp"`
	Status    string       `json:"status" gorm:"column:status"`
	Company   string       `json:"company" gorm:"column:company"`
	Equip     string       `json:"equip" gorm:"column:equip_type"`
	Join      string       `json:"join" gorm:"column:join_date"`
	Exp       string       `json:"exp" gorm:"column:exp_date"`
	License   string       `json:"license" gorm:"column:license_type"`
	MCU       string       `json:"mcu" gorm:"column:mcu_status"`
	// Medis + MedMonitor = Riwayat Medis: hanya boleh terlihat/berubah oleh
	// pemegang modul RBAC `medical` — handler mengosongkannya untuk yang lain.
	Medis      string `json:"medis" gorm:"column:med_history"`
	MedMonitor string `json:"medMonitor" gorm:"column:med_monitor"`
	Blood     string       `json:"blood" gorm:"column:blood_type"`
	BPJS      string       `json:"bpjs" gorm:"column:bpjs_no"`
	Mess      string       `json:"mess" gorm:"column:mess_name"`
	Kamar     string       `json:"kamar" gorm:"column:room_no"`
	HP        string       `json:"hp" gorm:"column:phone"`
	Emergency string       `json:"emg" gorm:"column:emergency_contact"`
	Foto      string       `json:"foto,omitempty" gorm:"column:photo_url"`
	Komp      []Competency `json:"komp,omitempty" gorm:"foreignKey:EmployeeID;references:ID"`
	CreatedAt time.Time    `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time    `json:"updatedAt" gorm:"column:updated_at"`
}

func (Employee) TableName() string { return "employees" }

// PendingRegistration: baris impor Excel karyawan yang DITAHAN karena
// departemennya tidak dikenal sistem (menu Karyawan → Pending Registrasi).
// NIK unik — impor ulang NIK yang sama memperbarui entrinya, dan impor yang
// akhirnya berhasil menghapusnya.
type PendingRegistration struct {
	ID        uint      `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	NIK       string    `json:"nik" gorm:"column:nik;uniqueIndex:uq_pending_registrations_nik"`
	Name      string    `json:"name" gorm:"column:name"`
	Dept      string    `json:"dept" gorm:"column:dept"`
	Pos       string    `json:"pos" gorm:"column:pos"`
	Reason    string    `json:"reason" gorm:"column:reason"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (PendingRegistration) TableName() string { return "pending_registrations" }
