-- 000031: klasifikasi Type EGI berdasarkan Eq. Class (permintaan user 1 Sep
-- 2026) — form Tambah Type EGI memilih Eq. Class dulu (dropdown dari master
-- eqclass) baru mengetik nama Type EGI-nya, dan daftar dikelompokkan per
-- kelas. Kolom menyimpan KODE eq class ('HD', 'EX', ...); '' = belum/tidak
-- terklasifikasi (mis. SPARE).
--
-- Seed di bawah adalah klasifikasi wajar untuk 29 label kanonik migrasi
-- 000026; admin bebas mengoreksinya per entri lewat menu Master → Type EGI.

ALTER TABLE master_egi_types ADD COLUMN IF NOT EXISTS eq_class VARCHAR(20) NOT NULL DEFAULT '';

UPDATE master_egi_types SET eq_class = v.cls
FROM (VALUES
    ('BUS',           'BUS'),
    ('COMPACTOR',     'CM'),
    ('D6-D85SS',      'DZ'),
    ('D8-155',        'DZ'),
    ('D9-375',        'DZ'),
    ('DRILL',         'DR'),
    ('FUEL TRUCK',    'FT'),
    ('GRADER',        'GD'),
    ('HD 465 / 773',  'HD'),
    ('HD 785 / 777',  'HD'),
    ('LIGHT VEHICLE', 'LV'),
    ('MANHAUL',       'MH'),
    ('PC 1200',       'EX'),
    ('PC 1250',       'EX'),
    ('PC 200',        'EX'),
    ('PC 2000',       'EX'),
    ('PC 2600',       'EX'),
    ('PC 350',        'EX'),
    ('PC 470',        'EX'),
    ('PC 6020',       'EX'),
    ('PC 870',        'EX'),
    ('SANY SYZ 440',  'HD'),
    ('SCANIA P410',   'LD'),
    ('SKT105',        'HD'),
    ('SKT130',        'HD'),
    ('SUPPORT TRUCK', 'ST'),
    ('VOLVO',         'LD'),
    ('WATER TRUCK',   'WT')
) AS v(name, cls)
WHERE master_egi_types.name = v.name
  AND master_egi_types.eq_class = '';
-- SPARE sengaja dibiarkan '' — bukan kelas alat.
