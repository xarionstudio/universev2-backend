-- Papan Status Unit harus memuat SEMUA unit aktif — unit idle yang tidak
-- terlihat adalah kebalikan dari MVP (mengurangi idle time unit tanpa
-- pasangan operator). Selama ini unit_statuses hanya berisi 8 baris seed:
-- unit lain di units_db tidak pernah punya baris status, dan PUT status
-- pada unit tanpa baris diam-diam meng-update 0 baris.
--
-- Backfill dari units_db (status diturunkan dari flag breakdown/standby);
-- sejak perubahan ini kode Go juga membuat baris status setiap unit baru
-- dibuat/diimpor.
INSERT INTO unit_statuses (unit_code, type_info, status, location, updated_note)
SELECT u.code,
       CONCAT_WS(' · ', NULLIF(u.egi, ''), NULLIF(u.product, '')),
       CASE
           WHEN u.is_breakdown THEN 'breakdown'
           WHEN u.is_standby THEN 'standby'
           ELSE 'ready'
       END,
       COALESCE(NULLIF(u.location, ''), NULLIF(u.work_area, ''), ''),
       ''
FROM units_db u
WHERE u.is_active = TRUE
  AND NOT EXISTS (SELECT 1 FROM unit_statuses s WHERE s.unit_code = u.code);
