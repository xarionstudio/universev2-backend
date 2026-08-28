-- Kompetensi SIMPER karyawan memakai TYPE EGI, bukan kode Eq. Class.
--
-- Seed lama mengisi employee_competencies.class_name dengan kode kelas
-- (DT/EX/GR). Matcher alokasi otomatis (fleet_repo.typeiEgi) dan form
-- karyawan (egiTypes) sama-sama berbahasa Type EGI ("HD 785 / 777",
-- "GRADER", ...), sehingga kompetensi ber-kode kelas tidak pernah match.
-- Petakan kode kelas lama yang dikenal ke Type EGI padanannya; nilai di
-- luar daftar dibiarkan (tampil sebagai opsi "nilai lama" di form untuk
-- diperbaiki manual).
UPDATE employee_competencies SET class_name = CASE class_name
    WHEN 'DT' THEN 'HD 785 / 777'
    WHEN 'EX' THEN 'PC 2000'
    WHEN 'GR' THEN 'GRADER'
    WHEN 'WT' THEN 'WATER TRUCK'
    WHEN 'LV' THEN 'LIGHT VEHICLE'
    ELSE class_name
END
WHERE class_name IN ('DT', 'EX', 'GR', 'WT', 'LV');
