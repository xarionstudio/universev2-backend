package model

import "time"

type User struct {
	ID                uint       `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	// Identitas login adalah NIK (unique — di Postgres lewat migrasi 000020,
	// di sqlite test lewat tag ini). Email opsional: boleh kosong, unik hanya
	// bila terisi (unique parsial di migrasi; tidak ditag di sini supaya
	// AutoMigrate test tidak menolak dua akun tanpa email).
	Email             string     `json:"email" gorm:"column:email"`
	Name              string     `json:"kar" gorm:"column:name"`
	NIK               *string    `json:"nik" gorm:"column:nik;uniqueIndex:uq_users_nik"`
	PasswordHash      string     `json:"-" gorm:"column:password_hash"`
	PasswordSalt      string     `json:"-" gorm:"column:password_salt"`
	IsActive          bool       `json:"on" gorm:"column:is_active"`
	Roles             []string   `json:"roles" gorm:"-"`
	PasswordChangedAt *time.Time `json:"pwAt,omitempty" gorm:"column:password_changed_at"`
	CreatedAt         time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt         time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

func (User) TableName() string { return "users" }

type UserRole struct {
	UserID uint `json:"userId" gorm:"column:user_id;primaryKey"`
	RoleID uint `json:"roleId" gorm:"column:role_id;primaryKey"`
}

func (UserRole) TableName() string { return "user_roles" }

type Role struct {
	ID          uint              `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	Name        string            `json:"name" gorm:"column:name"`
	Description string            `json:"desc" gorm:"column:description"`
	IsLocked    bool              `json:"locked" gorm:"column:is_locked"`
	Perms       map[string]string `json:"perms" gorm:"-"`
	CreatedAt   time.Time         `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt   time.Time         `json:"updatedAt" gorm:"column:updated_at"`
}

func (Role) TableName() string { return "roles" }

type RolePermission struct {
	RoleID          uint   `json:"roleId" gorm:"column:role_id;primaryKey"`
	ModuleName      string `json:"module" gorm:"column:module_name;primaryKey"`
	PermissionLevel string `json:"perm" gorm:"column:permission_level"`
}

func (RolePermission) TableName() string { return "role_permissions" }
