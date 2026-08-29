package config

import (
	"testing"
	"time"
)

func at(h, m int) time.Time {
	return time.Date(2026, 8, 28, h, m, 0, 0, time.UTC)
}

func TestParseTimeWindows(t *testing.T) {
	ws, err := ParseTimeWindows("03:00-07:00, 15:00-19:00")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(ws) != 2 {
		t.Fatalf("want 2 windows, got %d", len(ws))
	}
	if got := ws[0].String(); got != "03:00-07:00" {
		t.Errorf("String() = %q", got)
	}

	if ws, err := ParseTimeWindows("  "); err != nil || ws != nil {
		t.Errorf("kosong harus jadi nil tanpa error, got %v %v", ws, err)
	}
	for _, bad := range []string{"03:00", "25:00-07:00", "03:70-07:00", "abc-def"} {
		if _, err := ParseTimeWindows(bad); err == nil {
			t.Errorf("%q seharusnya ditolak", bad)
		}
	}
}

func TestWindowContainsExclusiveEnd(t *testing.T) {
	ws, _ := ParseTimeWindows("03:00-07:00,15:00-19:00")

	cases := []struct {
		t    time.Time
		want bool
	}{
		{at(2, 59), false},
		{at(3, 0), true},  // batas awal inklusif
		{at(6, 50), true}, // tick terakhir untuk interval 10 menit
		{at(7, 0), false}, // batas akhir eksklusif
		{at(12, 0), false},
		{at(15, 0), true},
		{at(18, 50), true},
		{at(19, 0), false},
	}
	for _, c := range cases {
		if got := InAnyWindow(ws, c.t); got != c.want {
			t.Errorf("InAnyWindow(%s) = %v, want %v", c.t.Format("15:04"), got, c.want)
		}
	}
}

func TestWindowCrossesMidnight(t *testing.T) {
	ws, _ := ParseTimeWindows("22:00-02:00")
	for _, c := range []struct {
		t    time.Time
		want bool
	}{
		{at(21, 59), false},
		{at(22, 0), true},
		{at(23, 30), true},
		{at(1, 59), true},
		{at(2, 0), false},
	} {
		if got := InAnyWindow(ws, c.t); got != c.want {
			t.Errorf("InAnyWindow(%s) = %v, want %v", c.t.Format("15:04"), got, c.want)
		}
	}
}

func TestNoWindowsMeansAlwaysOn(t *testing.T) {
	if !InAnyWindow(nil, at(4, 0)) {
		t.Error("daftar window kosong harus selalu mengizinkan")
	}
}
