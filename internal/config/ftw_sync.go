package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// TimeWindow adalah rentang jam-dinding harian tempat penarikan boleh jalan,
// mis. 03:00–07:00. Disimpan sebagai menit sejak tengah malam supaya
// pembandingannya tidak bergantung pada tanggal.
type TimeWindow struct {
	StartMin int
	EndMin   int
}

func (w TimeWindow) String() string {
	return fmt.Sprintf("%02d:%02d-%02d:%02d", w.StartMin/60, w.StartMin%60, w.EndMin/60, w.EndMin%60)
}

// Contains melaporkan apakah t (dalam zona sumber) jatuh di dalam window.
// Batas awal inklusif, batas akhir eksklusif: window 03:00-07:00 menjalankan
// tick terakhirnya pada 06:50 untuk interval 10 menit, bukan 07:00.
func (w TimeWindow) Contains(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	if w.StartMin <= w.EndMin {
		return m >= w.StartMin && m < w.EndMin
	}
	// Window yang melewati tengah malam, mis. 22:00-02:00.
	return m >= w.StartMin || m < w.EndMin
}

// ParseTimeWindows membaca daftar seperti "03:00-07:00,15:00-19:00".
// Daftar kosong berarti "tanpa batas jam" — worker jalan sepanjang hari.
func ParseTimeWindows(raw string) ([]TimeWindow, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out []TimeWindow
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, ok := strings.Cut(part, "-")
		if !ok {
			return nil, fmt.Errorf("window %q: format harus HH:MM-HH:MM", part)
		}
		start, err := parseHHMM(lo)
		if err != nil {
			return nil, fmt.Errorf("window %q: %w", part, err)
		}
		end, err := parseHHMM(hi)
		if err != nil {
			return nil, fmt.Errorf("window %q: %w", part, err)
		}
		out = append(out, TimeWindow{StartMin: start, EndMin: end})
	}
	return out, nil
}

func parseHHMM(s string) (int, error) {
	s = strings.TrimSpace(s)
	h, m, ok := strings.Cut(s, ":")
	if !ok {
		return 0, fmt.Errorf("jam %q harus HH:MM", s)
	}
	hh, err := strconv.Atoi(h)
	if err != nil || hh < 0 || hh > 23 {
		return 0, fmt.Errorf("jam %q di luar 00-23", s)
	}
	mm, err := strconv.Atoi(m)
	if err != nil || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("menit %q di luar 00-59", s)
	}
	return hh*60 + mm, nil
}

// InAnyWindow melaporkan apakah t masuk salah satu window. Daftar kosong =
// selalu boleh.
func InAnyWindow(windows []TimeWindow, t time.Time) bool {
	if len(windows) == 0 {
		return true
	}
	for _, w := range windows {
		if w.Contains(t) {
			return true
		}
	}
	return false
}
