-- 000031 down: cabut klasifikasi Eq. Class dari master Type EGI.
ALTER TABLE master_egi_types DROP COLUMN IF EXISTS eq_class;
