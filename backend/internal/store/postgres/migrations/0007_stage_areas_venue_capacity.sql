-- Panggung di dalam grid zona kursi (sel S di layout), disimpan sebagai daftar
-- persegi {row, col, rows, cols} yang sudah digabung oleh backend. Kursi tetap
-- di tabel seats; kolom ini hanya untuk menggambar panggung di peta kursi.
ALTER TABLE zones ADD COLUMN stage_areas jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(stage_areas) = 'array' AND jsonb_array_length(stage_areas) <= 10);

-- Kapasitas izin venue. Total kursi (termasuk yang diblokir) ditambah kuota
-- zona berdiri tidak boleh melebihinya; dicek backend dengan mengunci baris
-- event. Event lama dibiarkan NULL dan tidak divalidasi.
ALTER TABLE events ADD COLUMN venue_capacity int
    CHECK (venue_capacity IS NULL OR venue_capacity BETWEEN 1 AND 1000000);
