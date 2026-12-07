CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Personal Information & Kontak (Single-Row Table)
CREATE TABLE personal_information (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id = TRUE),
    brand_name VARCHAR(100) NOT NULL DEFAULT 'Brian',
    full_name VARCHAR(150) NOT NULL,
    tagline VARCHAR(255),
    bio TEXT NOT NULL,
    profile_image_object_key TEXT,
    profile_image_width INT,
    profile_image_height INT,
    email VARCHAR(150) NOT NULL,
    phone_whatsapp VARCHAR(30),
    city VARCHAR(100),
    instagram_url TEXT,
    youtube_url TEXT,
    tiktok_url TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Keunggulan (Poin-poin nilai jual Brian)
CREATE TABLE advantages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    point_text VARCHAR(255) NOT NULL,
    description TEXT,
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3a. Perangkat yang Digunakan (Kategori / Grup Gear)
CREATE TABLE gears (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title VARCHAR(150) NOT NULL,
    description TEXT,
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3b. Item Perangkat per Kategori (1 Kategori Gear -> Banyak Item + Gambar Masing-masing)
CREATE TABLE gear_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    gear_id UUID NOT NULL REFERENCES gears(id) ON DELETE CASCADE,
    name VARCHAR(150) NOT NULL,
    description TEXT,
    image_object_key TEXT NOT NULL,
    image_width INT,
    image_height INT,
    has_watermark BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 4. Layanan Fotografi
CREATE TABLE services (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title VARCHAR(150) NOT NULL,
    description TEXT NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 5. Alur Kerja Project
CREATE TABLE workflows (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    step_number INT NOT NULL,
    title VARCHAR(150) NOT NULL,
    description TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 6a. Projects (1 Project = Title, Desc, Cover Opsional, Maksimal 1 Video <= 5 MB)
CREATE TABLE projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug VARCHAR(180) NOT NULL UNIQUE,
    title VARCHAR(180) NOT NULL,
    description TEXT,
    event_date DATE,
    location VARCHAR(150),
    cover_image_object_key TEXT,
    cover_image_width INT,
    cover_image_height INT,
    cover_has_watermark BOOLEAN NOT NULL DEFAULT TRUE,
    video_object_key TEXT,
    video_size_bytes BIGINT,
    video_mime_type VARCHAR(80),
    is_featured BOOLEAN NOT NULL DEFAULT FALSE,
    is_published BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_video_max_5mb CHECK (
        video_size_bytes IS NULL OR video_size_bytes <= 5242880
    )
);

-- 6b. Sub-Project / Galeri Multi-Image per Project
CREATE TABLE project_images (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    caption VARCHAR(255),
    image_object_key TEXT NOT NULL,
    image_width INT,
    image_height INT,
    has_watermark BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 7. Admin Users (Login CMS)
CREATE TABLE admin_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username VARCHAR(80) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_advantages_order ON advantages (is_active, sort_order);
CREATE INDEX idx_gears_order ON gears (is_active, sort_order);
CREATE INDEX idx_gear_items_gear_order ON gear_items (gear_id, is_active, sort_order, created_at ASC);
CREATE INDEX idx_services_order ON services (is_active, sort_order);
CREATE INDEX idx_workflows_step ON workflows (step_number);
CREATE INDEX idx_projects_published_order ON projects (is_published, sort_order, created_at DESC);
CREATE INDEX idx_project_images_project_order ON project_images (project_id, sort_order);

CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_personal_info_updated_at BEFORE UPDATE ON personal_information FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_advantages_updated_at BEFORE UPDATE ON advantages FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_gears_updated_at BEFORE UPDATE ON gears FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_gear_items_updated_at BEFORE UPDATE ON gear_items FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_services_updated_at BEFORE UPDATE ON services FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_workflows_updated_at BEFORE UPDATE ON workflows FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_projects_updated_at BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_admin_users_updated_at BEFORE UPDATE ON admin_users FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 8a. Private Client Share Links
CREATE TABLE client_share_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    token VARCHAR(128) NOT NULL UNIQUE,
    client_name VARCHAR(150) NOT NULL,
    notes TEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    expires_at TIMESTAMPTZ NOT NULL,
    ip_policy VARCHAR(20) NOT NULL DEFAULT 'monitor' CHECK (ip_policy IN ('monitor', 'strict')),
    allowed_project_ids UUID[],
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 8b. Per-IP Access Control & Expiry Rules for Share Links
CREATE TABLE client_share_ip_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    share_link_id UUID NOT NULL REFERENCES client_share_links(id) ON DELETE CASCADE,
    ip_address INET NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'allowed' CHECK (status IN ('allowed', 'blocked')),
    expires_at TIMESTAMPTZ,
    access_count INT NOT NULL DEFAULT 1,
    user_agent TEXT,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_share_link_ip UNIQUE (share_link_id, ip_address)
);

-- 8c. Share Link Access Audit Logs
CREATE TABLE client_share_access_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    share_link_id UUID NOT NULL REFERENCES client_share_links(id) ON DELETE CASCADE,
    ip_address INET NOT NULL,
    user_agent TEXT,
    endpoint_accessed VARCHAR(255),
    was_blocked BOOLEAN NOT NULL DEFAULT FALSE,
    block_reason VARCHAR(60),
    accessed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_client_share_links_active_exp ON client_share_links (is_active, expires_at);
CREATE INDEX idx_client_share_ip_rules_link_seen ON client_share_ip_rules (share_link_id, last_seen_at DESC);
CREATE INDEX idx_client_share_access_logs_link_time ON client_share_access_logs (share_link_id, accessed_at DESC);

CREATE TRIGGER trg_client_share_links_updated_at BEFORE UPDATE ON client_share_links FOR EACH ROW EXECUTE FUNCTION set_updated_at();