package dto

// LoginRequest represents the login payload. Identitas akun adalah NIK
// (9 digit) — bukan email lagi; email kini hanya data kontak opsional.
type LoginRequest struct {
	NIK      string `json:"nik"`
	Password string `json:"password"`
}

// RegisterRequest represents the registration payload. Email opsional:
// boleh kosong, dan bila diisi harus berformat valid serta belum dipakai.
type RegisterRequest struct {
	Name     string `json:"name"`
	NIK      string `json:"nik"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Dept     string `json:"dept"`
	Pos      string `json:"pos"`
}

// RefreshTokenRequest represents a token refresh request
type RefreshTokenRequest struct {
	Token string `json:"token"`
}
