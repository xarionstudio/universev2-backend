-- Migration Up: revisi bagian SIMPER & Medis data karyawan (1 Sep 2026)
--
-- 1. employees.med_monitor  — Tingkat Pantau riwayat medis ('' | low | medium | high)
-- 2. employee_competencies.eq_class — "Pilih Kompetensi" (kode Eq. Class master),
--    berdampingan dengan class_name yang tetap berisi Type EGI (dipakai matcher
--    auto-alokasi — jangan diubah artinya)
-- 3. Modul RBAC baru `medical`: satu-satunya gerbang untuk MELIHAT/mengubah
--    riwayat medis (med_history + med_monitor). Diberikan ke role terkunci
--    (Superadmin — kontraknya "semua modul") dan role bernama Management;
--    role dibuat bila belum ada supaya instalasi baru langsung punya.

ALTER TABLE employees ADD COLUMN IF NOT EXISTS med_monitor VARCHAR(10) NOT NULL DEFAULT '';
ALTER TABLE employees DROP CONSTRAINT IF EXISTS chk_employees_med_monitor;
ALTER TABLE employees ADD CONSTRAINT chk_employees_med_monitor
    CHECK (med_monitor IN ('', 'low', 'medium', 'high'));

ALTER TABLE employee_competencies ADD COLUMN IF NOT EXISTS eq_class VARCHAR(100) NOT NULL DEFAULT '';

INSERT INTO roles (name, description, is_locked)
SELECT 'Management', 'Manajemen — memegang akses Riwayat Medis karyawan', FALSE
WHERE NOT EXISTS (SELECT 1 FROM roles WHERE name = 'Management');

INSERT INTO role_permissions (role_id, module_name, permission_level)
SELECT id, 'medical', 'manage'
FROM roles
WHERE is_locked = TRUE OR name = 'Management'
ON CONFLICT (role_id, module_name) DO NOTHING;
