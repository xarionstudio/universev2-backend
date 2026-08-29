package model

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// DateOnly adalah kolom DATE yang selalu berbentuk "YYYY-MM-DD" di JSON.
//
// Tanpa ini, driver Postgres mengembalikan kolom DATE sebagai time.Time dan
// GORM menuliskannya ke JSON sebagai "2026-08-28T00:00:00Z" — padahal DTO,
// filter date_from/date_to, dan frontend semuanya bicara "2026-08-28".
// Normalisasinya ditaruh di tipe, bukan di tiap query, supaya jalur baca mana
// pun (termasuk SQLite di test) menghasilkan bentuk yang sama.
type DateOnly string

func (d *DateOnly) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*d = ""
	case time.Time:
		*d = DateOnly(x.Format("2006-01-02"))
	case string:
		*d = DateOnly(firstTen(x))
	case []byte:
		*d = DateOnly(firstTen(string(x)))
	default:
		return fmt.Errorf("DateOnly: tipe tidak didukung %T", v)
	}
	return nil
}

func (d DateOnly) Value() (driver.Value, error) {
	if d == "" {
		return nil, nil
	}
	return string(d), nil
}

func firstTen(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

type FTWStatus string

// Empat status TERSIMPAN dihitung murni dari jam tidur saat submit;
// "spare" TIDAK pernah disimpan — ia status TURUNAN saat baca:
// fit + punya data absen (hadir/terlambat) pada tanggal log = spare,
// artinya operator boleh mengoperasikan unit (lihat ftw_repo.ftwRows).
// Revisi istilah 29 Agu 2026: band kurang tidur (dulu "spare") kini
// "istirahat" (label UI: Diistirahatkan) — migrasi 000028.
const (
	FTWStatusFit       FTWStatus = "fit"
	FTWStatusSpare     FTWStatus = "spare"
	FTWStatusIstirahat FTWStatus = "istirahat"
	FTWStatusPulang    FTWStatus = "pulang"
	FTWStatusBelum     FTWStatus = "belum"
)

// Note: Sleep thresholds are now dynamic from business_rules table
// Use FtwRules from service layer instead of these constants
// Default values: SleepFitMin=330, SleepSpare1HMin=300, SleepSpare2HMin=240

type FTWEval struct {
	Status    FTWStatus `json:"status"`
	RestHours int       `json:"restHours"`
	CanWork   bool      `json:"canWork"`
}

func EvaluateFTW(sleepMin *int) FTWEval {
	if sleepMin == nil || *sleepMin <= 0 {
		return FTWEval{Status: FTWStatusBelum, RestHours: 0, CanWork: false}
	}
	m := *sleepMin
	// Note: These thresholds should be passed as parameters from service layer
	// For now, using default values - migrate to business rules
	if m >= 330 {
		return FTWEval{Status: FTWStatusFit, RestHours: 0, CanWork: true}
	}
	if m >= 300 {
		return FTWEval{Status: FTWStatusIstirahat, RestHours: 1, CanWork: true}
	}
	if m >= 240 {
		return FTWEval{Status: FTWStatusIstirahat, RestHours: 2, CanWork: true}
	}
	return FTWEval{Status: FTWStatusPulang, RestHours: 0, CanWork: false}
}

type FTWRecord struct {
	ID  uint   `json:"-" gorm:"column:id;primaryKey;autoIncrement"`
	NIK string `json:"nik" gorm:"column:employee_nik"`
	// "->" = kolom hasil join, boleh dibaca tapi tidak ditulis;
	// "-:migration" mencegah AutoMigrate membuatkan kolomnya di ftw_logs.
	// Sebelumnya bertag "-" yang berarti diabaikan JUGA saat baca, sehingga
	// name/dept selalu kosong di respons meski query-nya sudah menjoin.
	Name        string    `json:"name" gorm:"->;-:migration"`
	Dept        string    `json:"dept" gorm:"->;-:migration"`
	Shift       string    `json:"shift" gorm:"column:shift"`
	SleepMin    *int      `json:"sleepMin" gorm:"column:sleep_minutes"`
	Sleep       string    `json:"sleep" gorm:"column:sleep_formatted"`
	St          FTWStatus `json:"st" gorm:"column:status"`
	RestHours   int       `json:"restHours" gorm:"column:rest_hours"`
	Hist        []int     `json:"hist" gorm:"-"`
	CanWork     bool      `json:"canWork" gorm:"column:can_work"`
	SendTime    string    `json:"sendTime" gorm:"column:send_time"`
	Date        DateOnly  `json:"date" gorm:"column:log_date"`
	SubmittedAt time.Time `json:"submittedAt" gorm:"column:submitted_at"`
	// Source membedakan input manual (POST /api/ftw/submit) dari hasil
	// penarikan terjadwal. Upsert worker menolak menimpa baris 'manual'.
	Source string `json:"source" gorm:"column:source;default:manual"`
	// SourceSummaryID = summaries.id di database wearable; hanya penelusuran.
	SourceSummaryID *int64 `json:"sourceSummaryId,omitempty" gorm:"column:source_summary_id"`
}

func (FTWRecord) TableName() string { return "ftw_logs" }

type FTWHistEntry struct {
	D         int       `json:"d"`
	ISO       string    `json:"iso"`
	Date      string    `json:"date"`
	St        int       `json:"st"`
	SleepMin  *int      `json:"sleepMin"`
	Sleep     string    `json:"sleep"`
	Status    FTWStatus `json:"status"`
	RestHours int       `json:"restHours"`
	SendTime  string    `json:"sendTime"`
}
