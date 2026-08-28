-- 000026: selaraskan kosakata tiga tabel master dengan yang BENAR-BENAR
-- dipakai sistem. Seed 000007 berisi singkatan model unit (HD785, DT777, ...)
-- yang tidak pernah dirujuk siapa pun; kompetensi SIMPER (migrasi 000023),
-- matcher auto-alokasi (typeiEgi), dan seluruh frontend memakai label
-- Type EGI kanonik. Modul master belum punya konsumen sampai wiring ini,
-- jadi isi lama aman diganti bersih.

-- 1. master_egi_types → 29 label Type EGI kanonik (code = name, kecuali dua
--    label ber-'/' yang kodenya di-slug-kan agar aman di segmen URL).
DELETE FROM master_egi_types;
INSERT INTO master_egi_types (code, name, is_active) VALUES
('BUS', 'BUS', TRUE),
('COMPACTOR', 'COMPACTOR', TRUE),
('D6-D85SS', 'D6-D85SS', TRUE),
('D8-155', 'D8-155', TRUE),
('D9-375', 'D9-375', TRUE),
('DRILL', 'DRILL', TRUE),
('FUEL TRUCK', 'FUEL TRUCK', TRUE),
('GRADER', 'GRADER', TRUE),
('HD465-773', 'HD 465 / 773', TRUE),
('HD785-777', 'HD 785 / 777', TRUE),
('LIGHT VEHICLE', 'LIGHT VEHICLE', TRUE),
('MANHAUL', 'MANHAUL', TRUE),
('PC 1200', 'PC 1200', TRUE),
('PC 1250', 'PC 1250', TRUE),
('PC 200', 'PC 200', TRUE),
('PC 2000', 'PC 2000', TRUE),
('PC 2600', 'PC 2600', TRUE),
('PC 350', 'PC 350', TRUE),
('PC 470', 'PC 470', TRUE),
('PC 6020', 'PC 6020', TRUE),
('PC 870', 'PC 870', TRUE),
('SANY SYZ 440', 'SANY SYZ 440', TRUE),
('SCANIA P410', 'SCANIA P410', TRUE),
('SKT105', 'SKT105', TRUE),
('SKT130', 'SKT130', TRUE),
('SPARE', 'SPARE', TRUE),
('SUPPORT TRUCK', 'SUPPORT TRUCK', TRUE),
('VOLVO', 'VOLVO', TRUE),
('WATER TRUCK', 'WATER TRUCK', TRUE)
ON CONFLICT (code) DO NOTHING;

-- 2. master_eq_classes → 22 kode kelas dua huruf yang dipakai
--    units_db.class_name (name = kode, description = kepanjangan).
DELETE FROM master_eq_classes;
INSERT INTO master_eq_classes (code, name, description, is_active) VALUES
('AMB', 'AMB', 'Ambulance', TRUE),
('BUS', 'BUS', 'Bus Karyawan', TRUE),
('CM', 'CM', 'Compactor', TRUE),
('CT', 'CT', 'Crane Truck', TRUE),
('DR', 'DR', 'Drill Machine', TRUE),
('DZ', 'DZ', 'Dozer', TRUE),
('EX', 'EX', 'Excavator', TRUE),
('FK', 'FK', 'Forklift', TRUE),
('FT', 'FT', 'Fuel Truck', TRUE),
('GD', 'GD', 'Grader', TRUE),
('HD', 'HD', 'Heavy Dump Truck (60-100 t)', TRUE),
('LB', 'LB', 'Lowboy', TRUE),
('LD', 'LD', 'Light Dump Truck (30-40 t)', TRUE),
('LT', 'LT', 'Light Truck', TRUE),
('LV', 'LV', 'Light Vehicle', TRUE),
('MH', 'MH', 'Manhaul', TRUE),
('PU', 'PU', 'Pompa Dewatering', TRUE),
('ST', 'ST', 'Service Truck', TRUE),
('TH', 'TH', 'Telehandler', TRUE),
('WE', 'WE', 'Wheel Excavator', TRUE),
('WF', 'WF', 'Waterfill Tower', TRUE),
('WT', 'WT', 'Water Truck', TRUE)
ON CONFLICT (code) DO NOTHING;

-- 3. master_areas → 22 lokasi pit/area kerja resmi site yang dipakai
--    units_db.work_area (code = name; category Mining/Non-Mining).
DELETE FROM master_areas;
INSERT INTO master_areas (code, name, category, is_active) VALUES
('Panel East Puncak Utara', 'Panel East Puncak Utara', 'Mining', TRUE),
('Panel East Puncak Selatan', 'Panel East Puncak Selatan', 'Mining', TRUE),
('Panel East Tengah', 'Panel East Tengah', 'Mining', TRUE),
('Panel East Bawah', 'Panel East Bawah', 'Mining', TRUE),
('Kasturi Puncak', 'Kasturi Puncak', 'Mining', TRUE),
('Kasturi Tengah', 'Kasturi Tengah', 'Mining', TRUE),
('Kasturi Bawah', 'Kasturi Bawah', 'Mining', TRUE),
('High Dump', 'High Dump', 'Mining', TRUE),
('Low Wall', 'Low Wall', 'Mining', TRUE),
('Ambalat', 'Ambalat', 'Mining', TRUE),
('Mandalika', 'Mandalika', 'Mining', TRUE),
('Disposal T4', 'Disposal T4', 'Mining', TRUE),
('Bank Soil', 'Bank Soil', 'Mining', TRUE),
('CPP33', 'CPP33', 'Non-Mining', TRUE),
('Workshop', 'Workshop', 'Non-Mining', TRUE),
('Pondok Kontainer V Point', 'Pondok Kontainer V Point', 'Non-Mining', TRUE),
('Parkiran T6', 'Parkiran T6', 'Non-Mining', TRUE),
('Parkitan Sebatik', 'Parkitan Sebatik', 'Non-Mining', TRUE),
('Parkiran Panel East', 'Parkiran Panel East', 'Non-Mining', TRUE),
('Stock Room T6', 'Stock Room T6', 'Non-Mining', TRUE),
('Readyline', 'Readyline', 'Non-Mining', TRUE),
('Parkiran Wash Bay', 'Parkiran Wash Bay', 'Non-Mining', TRUE)
ON CONFLICT (code) DO NOTHING;
