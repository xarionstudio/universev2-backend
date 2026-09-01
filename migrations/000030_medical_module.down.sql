-- Migration Down: cabut modul medical + kolom revisi SIMPER & Medis.
-- Role 'Management' sengaja TIDAK dihapus — bisa saja dibuat admin lewat UI
-- sebelum migrasi ini dan sudah dipegang user.

DELETE FROM role_permissions WHERE module_name = 'medical';

ALTER TABLE employees DROP CONSTRAINT IF EXISTS chk_employees_med_monitor;
ALTER TABLE employees DROP COLUMN IF EXISTS med_monitor;
ALTER TABLE employee_competencies DROP COLUMN IF EXISTS eq_class;
