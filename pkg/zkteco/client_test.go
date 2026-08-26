package zkteco

// White-box tests for the read-only ZKTeco binary client. Every test talks to
// an in-process mock TCP server (net.Listener on 127.0.0.1) — NO test ever
// touches an external network or a real device.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Codec tests
// ---------------------------------------------------------------------------

func TestCreateChecksum(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want uint16
	}{
		// sum=1 -> ~1 = -2 -> +65535 = 65533
		{"even-length", []byte{0x01, 0x00}, 65533},
		// sum=0x03e8+0x05=1005 -> ~1005=-1006 -> 64529 (odd trailing byte)
		{"odd-length", []byte{0xE8, 0x03, 0x05}, 64529},
		// sum=0 -> ~0=-1 -> +65535 = 65534 (pyzk quirk: NOT 65535)
		{"all-zero", []byte{0x00, 0x00, 0x00, 0x00}, 65534},
	}
	for _, tc := range cases {
		if got := createChecksum(tc.in); got != tc.want {
			t.Errorf("%s: createChecksum(% x) = %d, want %d", tc.name, tc.in, got, tc.want)
		}
	}
}

// encodeTestTime is the inverse of decodeTime, used to fabricate device
// timestamps in the mock.
func encodeTestTime(ts time.Time) uint32 {
	days := (ts.Year()-2000)*12*31 + (int(ts.Month())-1)*31 + ts.Day() - 1
	return uint32(days*86400 + ts.Hour()*3600 + ts.Minute()*60 + ts.Second())
}

func TestDecodeTimeRoundTrip(t *testing.T) {
	cases := []time.Time{
		time.Date(2025, 8, 25, 13, 45, 7, 0, time.Local),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local),  // midnight, year boundary
		time.Date(2025, 12, 31, 23, 59, 59, 0, time.Local),
		time.Date(2026, 2, 28, 4, 0, 0, 0, time.Local),
	}
	for _, want := range cases {
		if got := decodeTime(encodeTestTime(want)); !got.Equal(want) {
			t.Errorf("decodeTime round trip: got %v, want %v", got, want)
		}
	}
}

func TestMakeCommKeyVector(t *testing.T) {
	// Hand-computed with the pyzk algorithm: key=0, session=0x1234, ticks=50.
	got := makeCommKey(0, 0x1234, 50)
	want := []byte{0x61, 0x7D, 0x32, 0x6B}
	if !bytes.Equal(got, want) {
		t.Errorf("makeCommKey(0, 0x1234, 50) = % x, want % x", got, want)
	}
}

func TestParseAttendanceNIKPadding(t *testing.T) {
	// Two records: NIK null-padded, and NIK filling all 24 bytes.
	ts := time.Date(2025, 8, 25, 7, 1, 2, 0, time.Local)
	full := "123456789012345678901234"
	raw := attBuffer(
		mockAttRecord{uid: 1, nik: "501241789", status: 1, punch: 0, ts: ts},
		mockAttRecord{uid: 2, nik: full, status: 0, punch: 1, ts: ts},
	)
	recs, err := parseAttendanceData(raw)
	if err != nil {
		t.Fatalf("parseAttendanceData: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d records, want 2", len(recs))
	}
	if recs[0].NIK != "501241789" {
		t.Errorf("padded NIK = %q, want %q", recs[0].NIK, "501241789")
	}
	if recs[1].NIK != full {
		t.Errorf("full-width NIK = %q, want %q", recs[1].NIK, full)
	}
}

// ---------------------------------------------------------------------------
// Mock ZKTeco TCP device
// ---------------------------------------------------------------------------

type mockAttRecord struct {
	uid    uint16
	nik    string
	status byte
	punch  byte
	ts     time.Time
}

// attBuffer builds the raw attendance buffer: 4-byte total size prefix +
// 40-byte TCP records.
func attBuffer(recs ...mockAttRecord) []byte {
	body := make([]byte, 0, len(recs)*attRecordSize)
	for _, r := range recs {
		rec := make([]byte, attRecordSize)
		binary.LittleEndian.PutUint16(rec[0:2], r.uid)
		copy(rec[2:26], r.nik) // null-padded user_id char[24]
		rec[26] = r.status
		binary.LittleEndian.PutUint32(rec[27:31], encodeTestTime(r.ts))
		rec[31] = r.punch
		body = append(body, rec...)
	}
	buf := make([]byte, 4, 4+len(body))
	binary.LittleEndian.PutUint32(buf[:4], uint32(len(body)))
	return append(buf, body...)
}

const (
	mockModeBuffered = "buffered" // DATA_WRRQ ack + READ_BUFFER chunks
	mockModeDirect   = "direct"   // DATA_WRRQ answered with CMD_DATA directly
	mockModeLegacy   = "legacy"   // DATA_WRRQ rejected -> ATTLOG_RRQ fallback
)

type mockDevice struct {
	t            *testing.T
	ln           net.Listener
	session      uint16
	comKey       uint32
	authRequired bool
	attData      []byte
	mode         string
	prepareChunk bool // READ_BUFFER answered via PREPARE_DATA + DATA frames

	mu        sync.Mutex
	authed    bool
	gotExit   bool
	forbidden []uint16 // any non-read command received (must stay empty)
}

func newMockDevice(t *testing.T, attData []byte) *mockDevice {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("mock listen: %v", err)
	}
	m := &mockDevice{
		t:       t,
		ln:      ln,
		session: 0x1234,
		attData: attData,
		mode:    mockModeBuffered,
	}
	t.Cleanup(func() { ln.Close() })
	go m.serve()
	return m
}

func (m *mockDevice) addr() (string, int) {
	a := m.ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

func (m *mockDevice) serve() {
	for {
		conn, err := m.ln.Accept()
		if err != nil {
			return
		}
		m.handle(conn)
	}
}

func (m *mockDevice) handle(conn net.Conn) {
	defer conn.Close()
	for {
		cmd, reply, data, err := m.readFrame(conn)
		if err != nil {
			return
		}
		switch cmd {
		case cmdConnect:
			m.mu.Lock()
			needAuth := m.authRequired && !m.authed
			m.mu.Unlock()
			if needAuth {
				m.writeFrame(conn, cmdAckUnauth, reply, nil)
			} else {
				m.writeFrame(conn, cmdAckOK, reply, nil)
			}
		case cmdAuth:
			want := makeCommKey(m.comKey, uint32(m.session), 50)
			if bytes.Equal(data, want) {
				m.mu.Lock()
				m.authed = true
				m.mu.Unlock()
				m.writeFrame(conn, cmdAckOK, reply, nil)
			} else {
				m.writeFrame(conn, cmdAckUnauth, reply, nil)
			}
		case cmdDataWRRQ:
			switch m.mode {
			case mockModeDirect:
				m.writeFrame(conn, cmdData, reply, m.attData)
			case mockModeLegacy:
				m.writeFrame(conn, cmdAckError, reply, nil)
			default:
				ack := make([]byte, 5)
				binary.LittleEndian.PutUint32(ack[1:5], uint32(len(m.attData)))
				m.writeFrame(conn, cmdAckOK, reply, ack)
			}
		case cmdReadBuffer:
			if len(data) < 8 {
				m.t.Errorf("READ_BUFFER payload too short: %d", len(data))
				return
			}
			start := int(binary.LittleEndian.Uint32(data[0:4]))
			size := int(binary.LittleEndian.Uint32(data[4:8]))
			if start < 0 || start > len(m.attData) {
				m.t.Errorf("READ_BUFFER start out of range: %d", start)
				return
			}
			end := start + size
			if end > len(m.attData) {
				end = len(m.attData)
			}
			chunk := m.attData[start:end]
			if m.prepareChunk {
				m.streamData(conn, reply, chunk)
			} else {
				m.writeFrame(conn, cmdData, reply, chunk)
			}
		case cmdAttLogRRQ:
			// Legacy flow always streams via PREPARE_DATA.
			m.streamData(conn, reply, m.attData)
		case cmdFreeData:
			m.writeFrame(conn, cmdAckOK, reply, nil)
		case cmdExit:
			m.mu.Lock()
			m.gotExit = true
			m.mu.Unlock()
			m.writeFrame(conn, cmdAckOK, reply, nil)
		default:
			// Anything else (clears, writes, restarts...) is forbidden for
			// this read-only client — record it so tests can fail.
			m.mu.Lock()
			m.forbidden = append(m.forbidden, cmd)
			m.mu.Unlock()
			m.writeFrame(conn, cmdAckOK, reply, nil)
		}
	}
}

// streamData sends PREPARE_DATA(size) + the payload split over two CMD_DATA
// frames + a closing CMD_ACK_OK, mirroring real chunked device behaviour.
func (m *mockDevice) streamData(conn net.Conn, reply uint16, payload []byte) {
	hdr := make([]byte, 4)
	binary.LittleEndian.PutUint32(hdr, uint32(len(payload)))
	m.writeFrame(conn, cmdPrepData, reply, hdr)
	half := len(payload) / 2
	m.writeFrame(conn, cmdData, reply, payload[:half])
	m.writeFrame(conn, cmdData, reply, payload[half:])
	m.writeFrame(conn, cmdAckOK, reply, nil)
}

// readFrame reads one framed request and verifies the pyzk-style checksum
// (computed by the client with the pre-increment reply id).
func (m *mockDevice) readFrame(conn net.Conn) (cmd, reply uint16, data []byte, err error) {
	top := make([]byte, 8)
	if _, err = io.ReadFull(conn, top); err != nil {
		return 0, 0, nil, err
	}
	if binary.LittleEndian.Uint16(top[0:2]) != machinePrepareData1 ||
		binary.LittleEndian.Uint16(top[2:4]) != machinePrepareData2 {
		return 0, 0, nil, fmt.Errorf("bad magic % x", top[:4])
	}
	size := binary.LittleEndian.Uint32(top[4:8])
	body := make([]byte, size)
	if _, err = io.ReadFull(conn, body); err != nil {
		return 0, 0, nil, err
	}

	cmd = binary.LittleEndian.Uint16(body[0:2])
	got := binary.LittleEndian.Uint16(body[2:4])
	reply = binary.LittleEndian.Uint16(body[6:8])

	// Reconstruct the checksum input: checksum field zeroed and the reply id
	// rolled back by one (pyzk computes it before incrementing).
	clone := append([]byte(nil), body...)
	binary.LittleEndian.PutUint16(clone[2:4], 0)
	prev := int(reply) - 1
	if prev < 0 {
		prev = ushrtMax - 1
	}
	binary.LittleEndian.PutUint16(clone[6:8], uint16(prev))
	if want := createChecksum(clone); want != got {
		m.t.Errorf("cmd %d: bad checksum %d, want %d", cmd, got, want)
	}
	return cmd, reply, body[8:], nil
}

// writeFrame emits a framed response echoing the request's reply id.
func (m *mockDevice) writeFrame(conn net.Conn, cmd, reply uint16, data []byte) {
	inner := make([]byte, 8+len(data))
	binary.LittleEndian.PutUint16(inner[0:2], cmd)
	binary.LittleEndian.PutUint16(inner[4:6], m.session)
	binary.LittleEndian.PutUint16(inner[6:8], reply)
	copy(inner[8:], data)
	binary.LittleEndian.PutUint16(inner[2:4], createChecksum(inner))

	packet := make([]byte, 8+len(inner))
	binary.LittleEndian.PutUint16(packet[0:2], machinePrepareData1)
	binary.LittleEndian.PutUint16(packet[2:4], machinePrepareData2)
	binary.LittleEndian.PutUint32(packet[4:8], uint32(len(inner)))
	copy(packet[8:], inner)
	if _, err := conn.Write(packet); err != nil {
		m.t.Errorf("mock write cmd %d: %v", cmd, err)
	}
}

func (m *mockDevice) assertCleanShutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.gotExit {
		m.t.Error("client never sent CMD_EXIT")
	}
	if len(m.forbidden) > 0 {
		m.t.Errorf("client sent forbidden (non-read) commands: %v", m.forbidden)
	}
}

// ---------------------------------------------------------------------------
// End-to-end FetchAttLog tests against the mock
// ---------------------------------------------------------------------------

var sampleRecords = []mockAttRecord{
	{uid: 1, nik: "501241789", status: 1, punch: 0, ts: time.Date(2025, 8, 25, 7, 3, 12, 0, time.Local)},
	{uid: 2, nik: "512231613", status: 1, punch: 0, ts: time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)}, // midnight
	// Duplicate scan (same NIK, same timestamp) must survive parsing —
	// dedup is the ingestion layer's job, not the transport's.
	{uid: 1, nik: "501241789", status: 1, punch: 1, ts: time.Date(2025, 8, 25, 7, 3, 12, 0, time.Local)},
}

func assertSampleRecords(t *testing.T, recs []Record) {
	t.Helper()
	if len(recs) != len(sampleRecords) {
		t.Fatalf("got %d records, want %d", len(recs), len(sampleRecords))
	}
	for i, want := range sampleRecords {
		if recs[i].NIK != want.nik {
			t.Errorf("record %d NIK = %q, want %q", i, recs[i].NIK, want.nik)
		}
		if !recs[i].Timestamp.Equal(want.ts) {
			t.Errorf("record %d ts = %v, want %v", i, recs[i].Timestamp, want.ts)
		}
	}
}

func TestFetchAttLogBufferedWithAuth(t *testing.T) {
	m := newMockDevice(t, attBuffer(sampleRecords...))
	m.authRequired = true
	m.comKey = 0

	ip, port := m.addr()
	c := NewClient(ip, port, 0)
	recs, err := c.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog: %v", err)
	}
	assertSampleRecords(t, recs)
	m.assertCleanShutdown()
}

func TestFetchAttLogDirectData(t *testing.T) {
	m := newMockDevice(t, attBuffer(sampleRecords...))
	m.mode = mockModeDirect

	ip, port := m.addr()
	c := NewClient(ip, port, 0)
	recs, err := c.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog: %v", err)
	}
	assertSampleRecords(t, recs)
	m.assertCleanShutdown()
}

func TestFetchAttLogLegacyFallback(t *testing.T) {
	m := newMockDevice(t, attBuffer(sampleRecords...))
	m.mode = mockModeLegacy

	ip, port := m.addr()
	c := NewClient(ip, port, 0)
	recs, err := c.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog: %v", err)
	}
	assertSampleRecords(t, recs)
	m.assertCleanShutdown()
}

func TestFetchAttLogChunkedPrepareData(t *testing.T) {
	m := newMockDevice(t, attBuffer(sampleRecords...))
	m.prepareChunk = true // READ_BUFFER served via PREPARE_DATA + DATA frames

	ip, port := m.addr()
	c := NewClient(ip, port, 0)
	recs, err := c.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog: %v", err)
	}
	assertSampleRecords(t, recs)
	m.assertCleanShutdown()
}

func TestFetchAttLogMultiChunkLargeBuffer(t *testing.T) {
	// 2000 records * 40 bytes = 80000 bytes > maxChunkTCP (65472): forces
	// FetchAttLog to issue more than one CMD_READ_BUFFER chunk.
	base := time.Date(2025, 8, 1, 6, 0, 0, 0, time.Local)
	recs := make([]mockAttRecord, 2000)
	for i := range recs {
		recs[i] = mockAttRecord{
			uid:    uint16(i%500 + 1),
			nik:    fmt.Sprintf("5%08d", i),
			status: 1,
			ts:     base.Add(time.Duration(i) * time.Minute),
		}
	}
	m := newMockDevice(t, attBuffer(recs...))

	ip, port := m.addr()
	c := NewClient(ip, port, 0)
	got, err := c.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog: %v", err)
	}
	if len(got) != len(recs) {
		t.Fatalf("got %d records, want %d", len(got), len(recs))
	}
	// Spot-check first, boundary-of-chunk, and last records.
	for _, i := range []int{0, 1636, 1637, len(recs) - 1} {
		if got[i].NIK != recs[i].nik || !got[i].Timestamp.Equal(recs[i].ts) {
			t.Errorf("record %d = %+v, want nik=%s ts=%v", i, got[i], recs[i].nik, recs[i].ts)
		}
	}
	m.assertCleanShutdown()
}

func TestFetchAttLogWrongComKey(t *testing.T) {
	m := newMockDevice(t, attBuffer(sampleRecords...))
	m.authRequired = true
	m.comKey = 12345

	ip, port := m.addr()
	c := NewClient(ip, port, 999) // wrong key
	if _, err := c.FetchAttLog(); err == nil {
		t.Fatal("expected auth error, got nil")
	}
}

func TestFetchAttLogEmptyBuffer(t *testing.T) {
	m := newMockDevice(t, attBuffer()) // size prefix 0, no records

	ip, port := m.addr()
	c := NewClient(ip, port, 0)
	recs, err := c.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("got %d records, want 0", len(recs))
	}
	m.assertCleanShutdown()
}
