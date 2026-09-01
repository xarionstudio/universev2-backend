-- Aturan penulisan 29 Agu 2026: Product / Merek wajib HURUF KAPITAL —
-- di master_products (kode & nama) DAN kolom product units_db. Tanpa ini
-- "Hitachi" dan "HITACHI" hidup berdampingan sebagai dua merek berbeda di
-- dropdown form unit. Jalur tulis backend kini menegakkannya
-- (normalizeMasterEntry + FleetRepo.Create/Update/BulkCreateUnitDB).

-- Dedupe defensif: entri master yang hanya beda kapitalisasi ditinggal satu
-- (id terkecil) sebelum di-upper, supaya unique constraint tidak meledak.
DELETE FROM master_products a
    USING master_products b
    WHERE a.id > b.id AND LOWER(a.name) = LOWER(b.name);

UPDATE master_products SET code = UPPER(code), name = UPPER(name);

UPDATE units_db SET product = UPPER(product) WHERE product <> UPPER(product);
