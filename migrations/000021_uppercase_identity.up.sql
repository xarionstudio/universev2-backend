-- Nama, Posisi, dan Departemen dikunci HURUF KAPITAL (keputusan produk
-- 28 Agu 2026). Jalur tulis baru menormalkan lewat internalpkg.UpperTrim;
-- migrasi ini menormalkan data lama supaya tampilan, filter, dan tautan
-- akun-karyawan tidak campur kapitalisasi.
--
-- auth_form_options ber-unique(kind, name): kembar yang hanya beda
-- kapitalisasi dibuang dulu (pemenang: id terkecil) supaya UPDATE-nya
-- tidak menabrak constraint.
DELETE FROM auth_form_options a
USING auth_form_options b
WHERE a.kind = b.kind
  AND UPPER(a.name) = UPPER(b.name)
  AND a.id > b.id;

UPDATE auth_form_options SET name = UPPER(name);
UPDATE employees SET name = UPPER(name), dept = UPPER(dept), pos = UPPER(pos);
UPDATE users SET name = UPPER(name);
