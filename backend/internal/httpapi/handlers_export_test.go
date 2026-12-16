package httpapi

import (
	"testing"
	"time"
)

// FR-16: nama atau email pembeli yang diawali karakter rumus tidak boleh
// dijalankan spreadsheet saat CSV dibuka (CSV injection).
func TestCSVSafe(t *testing.T) {
	cases := map[string]string{
		"=HYPERLINK(\"http://x\")": "'=HYPERLINK(\"http://x\")",
		"+62812":                   "'+62812",
		"-1+1":                     "'-1+1",
		"@SUM(A1)":                 "'@SUM(A1)",
		"\tTab":                    "'\tTab",
		"Sari Rahayu":              "Sari Rahayu",
		"ZTX-20261214-ABC123":      "ZTX-20261214-ABC123",
		"":                         "",
	}
	for in, want := range cases {
		if got := csvSafe(in); got != want {
			t.Fatalf("csvSafe(%q) = %q, harus %q", in, got, want)
		}
	}
}

func TestCSVTimeInWIB(t *testing.T) {
	ts := time.Date(2026, 12, 14, 3, 30, 0, 0, time.UTC)
	if got := csvTime(&ts); got != "2026-12-14 10:30:00" {
		t.Fatalf("waktu harus dalam WIB, dapat %q", got)
	}
	if csvTime(nil) != "" {
		t.Fatal("waktu kosong harus sel kosong")
	}
}
