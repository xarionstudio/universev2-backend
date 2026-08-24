-- Auth page (login/register) appearance & register form options.
--
-- auth_slides: gambar yang dirotasi otomatis (5 detik) di panel kiri halaman
-- login & register. image_url boleh menunjuk aset public frontend ("/xxx.avif")
-- maupun hasil upload backend ("/uploads/auth-slides/xxx.jpg").
--
-- auth_form_options: pilihan dropdown Posisi & Departemen pada formulir
-- registrasi. kind ∈ ('position', 'department').

CREATE TABLE IF NOT EXISTS auth_slides (
    id SERIAL PRIMARY KEY,
    title VARCHAR(100) NOT NULL DEFAULT '',
    image_url TEXT NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS auth_form_options (
    id SERIAL PRIMARY KEY,
    kind VARCHAR(20) NOT NULL CHECK (kind IN ('position', 'department')),
    name VARCHAR(100) NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (kind, name)
);

-- Seed slide dari aset public frontend yang sudah ada
INSERT INTO auth_slides (title, image_url, sort_order, is_active)
SELECT v.title, v.image_url, v.sort_order, TRUE
FROM (VALUES
    ('Fleet Operations', '/login-bg.avif', 0),
    ('Mining Site', '/register-bg.avif', 1),
    ('Heavy Unit', '/unit-16.avif', 2)
) AS v(title, image_url, sort_order)
WHERE NOT EXISTS (SELECT 1 FROM auth_slides);

-- Seed opsi mengikuti konstanta lama yang di-hardcode di halaman register
INSERT INTO auth_form_options (kind, name, sort_order) VALUES
    ('position', 'Operator Dump Truck', 0),
    ('position', 'Operator Digger', 1),
    ('position', 'Foreman', 2),
    ('position', 'Supervisor', 3),
    ('position', 'Admin Roster', 4),
    ('department', 'Operation', 0),
    ('department', 'Plant', 1),
    ('department', 'SDI', 2),
    ('department', 'HRGA', 3),
    ('department', 'SHE', 4)
ON CONFLICT (kind, name) DO NOTHING;
