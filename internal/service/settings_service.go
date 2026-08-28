package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"universev/internal/model"
	internalpkg "universev/internal/pkg"
	"universev/internal/repository"
)

type SettingsService struct {
	repo *repository.SettingsRepo
}

func NewSettingsService(repo *repository.SettingsRepo) *SettingsService {
	return &SettingsService{repo: repo}
}

func (s *SettingsService) GetAppSettings() (*model.AppSettings, error) {
	settings, err := s.repo.GetAppSettings()
	if err != nil {
		return nil, err
	}
	return &settings, nil
}

func (s *SettingsService) UpdateAppSettings(settings model.AppSettings) error {
	if internalpkg.IsTrimmedEmpty(settings.AppName) {
		settings.AppName = "universev"
	}
	return s.repo.UpdateAppSettings(settings)
}

func (s *SettingsService) GetAudioSchedules() ([]model.AudioSchedule, error) {
	return s.repo.GetAudioSchedules()
}

func (s *SettingsService) CreateAudioSchedule(a *model.AudioSchedule) error {
	if internalpkg.IsTrimmedEmpty(a.Title) {
		return fmt.Errorf("audio schedule title is required")
	}
	if internalpkg.IsTrimmedEmpty(a.When) {
		return fmt.Errorf("trigger time is required")
	}
	return s.repo.CreateAudioSchedule(a)
}

func (s *SettingsService) UpdateAudioSchedule(id string, a *model.AudioSchedule) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("audio schedule ID is required")
	}
	if internalpkg.IsTrimmedEmpty(a.Title) {
		return fmt.Errorf("audio schedule title is required")
	}
	if internalpkg.IsTrimmedEmpty(a.When) {
		return fmt.Errorf("trigger time is required")
	}
	return s.repo.UpdateAudioSchedule(id, a)
}

func (s *SettingsService) DeleteAudioSchedule(id string) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("audio schedule ID is required")
	}
	return s.repo.DeleteAudioSchedule(id)
}

func (s *SettingsService) GetDisplays(kind string) ([]model.DisplayDevice, error) {
	return s.repo.GetDisplays(kind)
}

func (s *SettingsService) CreateDisplay(d *model.DisplayDevice) error {
	if internalpkg.IsTrimmedEmpty(d.Name) {
		return fmt.Errorf("display name is required")
	}
	if internalpkg.IsTrimmedEmpty(d.Loc) {
		return fmt.Errorf("display location is required")
	}
	return s.repo.CreateDisplay(d)
}

func (s *SettingsService) UpdateDisplay(id string, d *model.DisplayDevice) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("display ID is required")
	}
	if internalpkg.IsTrimmedEmpty(d.Name) {
		return fmt.Errorf("display name is required")
	}
	if internalpkg.IsTrimmedEmpty(d.Loc) {
		return fmt.Errorf("display location is required")
	}
	return s.repo.UpdateDisplay(id, d)
}

func (s *SettingsService) DeleteDisplay(id string) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("display ID is required")
	}
	return s.repo.DeleteDisplay(id)
}

// Auth Page (login/register slideshow + register form options)

// GetAuthPageConfig composes the public payload for the login/register pages:
// active slides plus active position/department names.
func (s *SettingsService) GetAuthPageConfig() (*model.AuthPageConfig, error) {
	slides, err := s.repo.GetAuthSlides(true)
	if err != nil {
		return nil, err
	}
	positions, err := s.repo.GetAuthOptions("position", true)
	if err != nil {
		return nil, err
	}
	departments, err := s.repo.GetAuthOptions("department", true)
	if err != nil {
		return nil, err
	}

	posNames := make([]string, 0, len(positions))
	for _, p := range positions {
		posNames = append(posNames, p.Name)
	}
	deptNames := make([]string, 0, len(departments))
	for _, d := range departments {
		deptNames = append(deptNames, d.Name)
	}

	return &model.AuthPageConfig{
		Slides:      slides,
		Positions:   posNames,
		Departments: deptNames,
	}, nil
}

func (s *SettingsService) GetAuthSlides() ([]model.AuthSlide, error) {
	return s.repo.GetAuthSlides(false)
}

func (s *SettingsService) CreateAuthSlide(slide *model.AuthSlide) error {
	if internalpkg.IsTrimmedEmpty(slide.ImageURL) {
		return fmt.Errorf("slide image is required")
	}
	// Kolom title VARCHAR(100) — tolak di sini supaya jadi 422 berpesan
	// jelas, bukan 500 SQLSTATE 22001 mentah dari Postgres.
	if len([]rune(slide.Title)) > 100 {
		return fmt.Errorf("slide title is too long (max 100 characters)")
	}
	return s.repo.CreateAuthSlide(slide)
}

func (s *SettingsService) UpdateAuthSlide(id string, slide *model.AuthSlide) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("slide ID is required")
	}
	if len([]rune(slide.Title)) > 100 {
		return fmt.Errorf("slide title is too long (max 100 characters)")
	}
	return s.repo.UpdateAuthSlide(id, slide)
}

func (s *SettingsService) DeleteAuthSlide(id string) (*model.AuthSlide, error) {
	if internalpkg.IsTrimmedEmpty(id) {
		return nil, fmt.Errorf("slide ID is required")
	}
	// Ambil dulu supaya handler bisa menghapus berkas upload-nya
	slide, err := s.repo.GetAuthSlideByID(id)
	if err != nil {
		return nil, fmt.Errorf("slide not found")
	}
	if err := s.repo.DeleteAuthSlide(id); err != nil {
		return nil, err
	}
	return slide, nil
}

func (s *SettingsService) GetAuthOptions(kind string) ([]model.AuthFormOption, error) {
	if kind != "" && kind != "position" && kind != "department" {
		return nil, fmt.Errorf("option kind must be 'position' or 'department'")
	}
	return s.repo.GetAuthOptions(kind, false)
}

func (s *SettingsService) CreateAuthOption(o *model.AuthFormOption) error {
	if o.Kind != "position" && o.Kind != "department" {
		return fmt.Errorf("option kind must be 'position' or 'department'")
	}
	if internalpkg.IsTrimmedEmpty(o.Name) {
		return fmt.Errorf("option name is required")
	}
	// Nama opsi dikunci HURUF KAPITAL — satu aturan dengan nama/posisi/dept
	// karyawan, dan menjaga unique(kind,name) dari kembar beda kapitalisasi.
	o.Name = internalpkg.UpperTrim(o.Name)
	// Kolom name VARCHAR(100) — lihat catatan di CreateAuthSlide.
	if len([]rune(o.Name)) > 100 {
		return fmt.Errorf("option name is too long (max 100 characters)")
	}
	return s.repo.CreateAuthOption(o)
}

func (s *SettingsService) UpdateAuthOption(id string, o *model.AuthFormOption) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("option ID is required")
	}
	if internalpkg.IsTrimmedEmpty(o.Name) {
		return fmt.Errorf("option name is required")
	}
	o.Name = internalpkg.UpperTrim(o.Name)
	if len([]rune(o.Name)) > 100 {
		return fmt.Errorf("option name is too long (max 100 characters)")
	}
	return s.repo.UpdateAuthOption(id, o)
}

func (s *SettingsService) DeleteAuthOption(id string) error {
	if internalpkg.IsTrimmedEmpty(id) {
		return fmt.Errorf("option ID is required")
	}
	return s.repo.DeleteAuthOption(id)
}

// Business Rules

func (s *SettingsService) GetAllBusinessRules() ([]model.BusinessRule, error) {
	return s.repo.GetAllBusinessRules()
}

func (s *SettingsService) GetBusinessRuleByCategory(category string) (*model.BusinessRule, error) {
	return s.repo.GetBusinessRuleByCategory(category)
}

func (s *SettingsService) UpsertBusinessRule(category string, rulesJSON string, updatedBy string) error {
	return s.repo.UpsertBusinessRule(category, rulesJSON, updatedBy)
}

// Registration (role default untuk akun yang baru mendaftar)

const (
	// RegistrationRuleCategory adalah category di tabel business_rules yang
	// menyimpan aturan pendaftaran (rules JSON: {"defaultRoleId":"3"}).
	RegistrationRuleCategory = "registration"
	// FallbackRegistrationRoleID = Viewer (seed 000002) — dipakai bila
	// pengaturan kosong/rusak supaya pendaftaran tidak pernah gagal.
	FallbackRegistrationRoleID = "3"
)

// defaultRoleIDFromRules mengambil defaultRoleId dari string JSON rules.
// Mengembalikan "" bila JSON rusak / field kosong — pemanggil yang fallback.
// Nilai angka ditoleransi karena category ini juga bisa ditulis lewat
// endpoint business-rules generik.
func defaultRoleIDFromRules(rulesJSON string) string {
	var rules map[string]interface{}
	if err := json.Unmarshal([]byte(rulesJSON), &rules); err != nil {
		return ""
	}
	switch v := rules["defaultRoleId"].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		if v > 0 && v == float64(uint64(v)) {
			return strconv.FormatUint(uint64(v), 10)
		}
	}
	return ""
}

// GetRegistrationDefaultRoleID membaca role default pendaftar baru dari
// business_rules; fallback aman ke Viewer bila belum diatur/rusak.
// Catatan: validasi "role masih ada & tidak terkunci" dilakukan pemakai
// (handler settings / AuthService.Register) karena butuh RoleRepo.
func (s *SettingsService) GetRegistrationDefaultRoleID() string {
	rule, err := s.repo.GetBusinessRuleByCategory(RegistrationRuleCategory)
	if err != nil {
		return FallbackRegistrationRoleID
	}
	if id := defaultRoleIDFromRules(rule.Rules); id != "" {
		return id
	}
	return FallbackRegistrationRoleID
}

// SetRegistrationDefaultRoleID menyimpan role default pendaftar baru.
// Key lain pada category "registration" (bila ada) tetap dipertahankan.
func (s *SettingsService) SetRegistrationDefaultRoleID(roleID string, updatedBy string) error {
	if internalpkg.IsTrimmedEmpty(roleID) {
		return fmt.Errorf("default role is required")
	}
	rules := map[string]interface{}{}
	if rule, err := s.repo.GetBusinessRuleByCategory(RegistrationRuleCategory); err == nil {
		// JSON lama rusak → mulai dari objek kosong
		_ = json.Unmarshal([]byte(rule.Rules), &rules)
		if rules == nil {
			rules = map[string]interface{}{}
		}
	}
	rules["defaultRoleId"] = strings.TrimSpace(roleID)
	buf, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	return s.repo.UpsertBusinessRule(RegistrationRuleCategory, string(buf), updatedBy)
}
