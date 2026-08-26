// Package zkteco implements a READ-ONLY client for the ZKTeco binary TCP
// protocol on port 4370, faithful to the well-established pyzk/zklib
// algorithms (TCP framing, ones-complement checksum, commkey auth, buffered
// attendance reads).
//
// SAFETY: this package deliberately exposes NO delete/write/restart commands.
// The only commands it ever sends are: CMD_CONNECT, CMD_AUTH, CMD_DATA_WRRQ /
// CMD_ATTLOG_RRQ / CMD_READ_BUFFER (attendance reads), CMD_FREE_DATA (frees
// the device's transfer buffer only, never its stored logs) and CMD_EXIT.
// Do NOT add clearing/writing commands here.
package zkteco

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// Command constants (subset, read-only) — values match pyzk const.py.
const (
	cmdConnect    = 1000 // CMD_CONNECT
	cmdExit       = 1001 // CMD_EXIT
	cmdAuth       = 1102 // CMD_AUTH
	cmdAckOK      = 2000 // CMD_ACK_OK
	cmdAckError   = 2001 // CMD_ACK_ERROR
	cmdAckUnauth  = 2005 // CMD_ACK_UNAUTH
	cmdPrepData   = 1500 // CMD_PREPARE_DATA
	cmdData       = 1501 // CMD_DATA
	cmdFreeData   = 1502 // CMD_FREE_DATA
	cmdDataWRRQ   = 1503 // CMD_DATA_WRRQ (_CMD_PREPARE_BUFFER in pyzk)
	cmdReadBuffer = 1504 // _CMD_READ_BUFFER
	cmdAttLogRRQ  = 13   // CMD_ATTLOG_RRQ (legacy fallback)
)

const (
	// TCP top-header magic: MACHINE_PREPARE_DATA_1 (0x5050) + _2 (0x7D82),
	// wire bytes 50 50 82 7D.
	machinePrepareData1 = 0x5050
	machinePrepareData2 = 0x7D82

	ushrtMax = 65535

	// Max chunk size for buffered reads over TCP (pyzk: 0xFFc0).
	maxChunkTCP = 0xFFc0

	// TCP attendance record layout: uid(2) user_id(24) status(1)
	// timestamp(4) punch(1) reserved(8) = 40 bytes.
	attRecordSize = 40
)

// Record is one attendance scan. The shape mirrors
// solutionx100c.AttendanceRecord so the worker can treat both clients
// uniformly.
type Record struct {
	NIK       string    `json:"nik"`
	Timestamp time.Time `json:"timestamp"`
	Status    int       `json:"status"`
}

// Client talks to one device. It is not safe for concurrent use.
type Client struct {
	IPAddress string
	Port      int
	ComKey    int

	// ConnTimeout covers dial + per command-reply round trip.
	ConnTimeout time.Duration
	// DataTimeout covers reads during large attendance transfers.
	DataTimeout time.Duration

	conn        net.Conn
	sessionID   uint16
	replyID     uint16
	lastSession uint16 // session field of the most recent frame received
}

// NewClient builds a read-only binary-protocol client (default port 4370).
func NewClient(ip string, port int, comKey int) *Client {
	if port <= 0 {
		port = 4370
	}
	return &Client{
		IPAddress:   ip,
		Port:        port,
		ComKey:      comKey,
		ConnTimeout: 5 * time.Second,
		DataTimeout: 30 * time.Second,
	}
}

// FetchAttLog connects, authenticates if the device demands it, downloads the
// full attendance log (never clearing it) and disconnects with CMD_EXIT.
func (c *Client) FetchAttLog() ([]Record, error) {
	if err := c.connect(); err != nil {
		return nil, err
	}
	// Always send CMD_EXIT, even on failure paths.
	defer c.Close()

	raw, err := c.readAttendanceData()
	if err != nil {
		return nil, err
	}

	return parseAttendanceData(raw)
}

// Close sends CMD_EXIT (best effort) and closes the socket. Safe to call
// multiple times.
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	// Best-effort polite disconnect; ignore reply errors, the socket is
	// closed regardless.
	_, _, _ = c.sendCommand(cmdExit, nil, c.ConnTimeout)
	err := c.conn.Close()
	c.conn = nil
	return err
}

// ---------------------------------------------------------------------------
// Connection / handshake
// ---------------------------------------------------------------------------

func (c *Client) connect() error {
	addr := net.JoinHostPort(c.IPAddress, fmt.Sprintf("%d", c.Port))
	conn, err := net.DialTimeout("tcp", addr, c.ConnTimeout)
	if err != nil {
		return fmt.Errorf("connection failed to %s: %w", addr, err)
	}
	c.conn = conn
	c.sessionID = 0
	// pyzk starts at USHRT_MAX-1 so the first packet goes out with reply id 0.
	c.replyID = ushrtMax - 1

	cmd, _, err := c.sendCommand(cmdConnect, nil, c.ConnTimeout)
	if err != nil {
		conn.Close()
		c.conn = nil
		return fmt.Errorf("connect handshake with %s failed: %w", addr, err)
	}

	switch cmd {
	case cmdAckOK:
		return nil
	case cmdAckUnauth:
		// Device demands the comm key: authenticate with pyzk's make_commkey.
		key := makeCommKey(uint32(c.ComKey), uint32(c.sessionID), 50)
		acmd, _, err := c.sendCommand(cmdAuth, key, c.ConnTimeout)
		if err != nil {
			conn.Close()
			c.conn = nil
			return fmt.Errorf("auth with %s failed: %w", addr, err)
		}
		if acmd != cmdAckOK {
			c.Close()
			return fmt.Errorf("auth rejected by %s (comkey mismatch?), reply=%d", addr, acmd)
		}
		return nil
	default:
		c.Close()
		return fmt.Errorf("unexpected connect reply %d from %s", cmd, addr)
	}
}

// ---------------------------------------------------------------------------
// Attendance download (read-only)
// ---------------------------------------------------------------------------

// readAttendanceData returns the raw attendance buffer (still carrying its
// 4-byte size prefix). Primary path is the buffered CMD_DATA_WRRQ read; when
// the device does not support it we fall back to the legacy
// CMD_ATTLOG_RRQ + CMD_PREPARE_DATA/CMD_DATA flow.
func (c *Client) readAttendanceData() ([]byte, error) {
	data, err := c.readWithBuffer(cmdAttLogRRQ)
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, errWRRQUnsupported) {
		// Transport/protocol failure mid-stream: the socket state is not
		// clean enough for a fallback attempt, surface the error.
		return nil, err
	}

	// Fallback: legacy direct read.
	legacy, lerr := c.readLegacy(cmdAttLogRRQ)
	if lerr != nil {
		return nil, fmt.Errorf("buffered read failed (%v); legacy read failed: %w", err, lerr)
	}
	return legacy, nil
}

// errWRRQUnsupported marks a device that rejected CMD_DATA_WRRQ, allowing a
// clean fallback to the legacy read flow.
var errWRRQUnsupported = errors.New("CMD_DATA_WRRQ not supported by device")

// readWithBuffer mirrors pyzk read_with_buffer for TCP: CMD_DATA_WRRQ with
// payload <b=1><h=command><i=fct><i=ext>, then either an immediate CMD_DATA
// reply or an ACK carrying the total size followed by CMD_READ_BUFFER chunks.
// Finishes with CMD_FREE_DATA (frees the transfer buffer only — the stored
// attendance log on the device is untouched).
func (c *Client) readWithBuffer(command uint16) ([]byte, error) {
	payload := make([]byte, 11)
	payload[0] = 1
	binary.LittleEndian.PutUint16(payload[1:3], command)
	// fct (4 bytes) and ext (4 bytes) stay zero.

	cmd, data, err := c.sendCommand(cmdDataWRRQ, payload, c.DataTimeout)
	if err != nil {
		return nil, err
	}

	switch cmd {
	case cmdData:
		// Whole buffer arrived in a single framed reply.
		c.freeData()
		return data, nil
	case cmdAckOK:
		if len(data) < 5 {
			return nil, fmt.Errorf("short DATA_WRRQ ack (%d bytes)", len(data))
		}
		size := int(binary.LittleEndian.Uint32(data[1:5]))
		buf := make([]byte, 0, size)
		start := 0
		for start < size {
			chunk := size - start
			if chunk > maxChunkTCP {
				chunk = maxChunkTCP
			}
			part, err := c.readChunk(start, chunk)
			if err != nil {
				return nil, fmt.Errorf("read chunk %d:[%d]: %w", start, chunk, err)
			}
			buf = append(buf, part...)
			start += chunk
		}
		c.freeData()
		return buf, nil
	default:
		return nil, fmt.Errorf("%w: reply=%d", errWRRQUnsupported, cmd)
	}
}

// readChunk mirrors pyzk __read_chunk: CMD_READ_BUFFER with <i=start><i=size>;
// the reply is either CMD_DATA directly or CMD_PREPARE_DATA followed by
// CMD_DATA frames and a closing ack.
func (c *Client) readChunk(start, size int) ([]byte, error) {
	payload := make([]byte, 8)
	binary.LittleEndian.PutUint32(payload[0:4], uint32(start))
	binary.LittleEndian.PutUint32(payload[4:8], uint32(size))

	cmd, data, err := c.sendCommand(cmdReadBuffer, payload, c.DataTimeout)
	if err != nil {
		return nil, err
	}
	return c.receiveChunkBody(cmd, data)
}

// readLegacy issues the plain command (CMD_ATTLOG_RRQ) and receives the
// CMD_PREPARE_DATA/CMD_DATA stream, then frees the transfer buffer.
func (c *Client) readLegacy(command uint16) ([]byte, error) {
	cmd, data, err := c.sendCommand(command, nil, c.DataTimeout)
	if err != nil {
		return nil, err
	}
	body, err := c.receiveChunkBody(cmd, data)
	if err != nil {
		return nil, err
	}
	c.freeData()
	return body, nil
}

// receiveChunkBody handles both data-reply shapes (pyzk __recieve_chunk):
// CMD_DATA carries the bytes directly; CMD_PREPARE_DATA announces a size and
// the bytes follow as CMD_DATA frames closed by an ack.
func (c *Client) receiveChunkBody(cmd uint16, data []byte) ([]byte, error) {
	switch cmd {
	case cmdData:
		return data, nil
	case cmdPrepData:
		if len(data) < 4 {
			return nil, fmt.Errorf("short PREPARE_DATA reply (%d bytes)", len(data))
		}
		size := int(binary.LittleEndian.Uint32(data[:4]))
		buf := make([]byte, 0, size)
		for len(buf) < size {
			fcmd, fdata, err := c.readFrame(c.DataTimeout)
			if err != nil {
				return nil, fmt.Errorf("reading data frames: %w", err)
			}
			if fcmd != cmdData {
				return nil, fmt.Errorf("expected CMD_DATA frame, got %d", fcmd)
			}
			buf = append(buf, fdata...)
		}
		// Closing ack after the data stream.
		acmd, _, err := c.readFrame(c.DataTimeout)
		if err != nil {
			return nil, fmt.Errorf("reading closing ack: %w", err)
		}
		if acmd != cmdAckOK {
			return nil, fmt.Errorf("expected CMD_ACK_OK after data, got %d", acmd)
		}
		if len(buf) > size {
			buf = buf[:size]
		}
		return buf, nil
	default:
		return nil, fmt.Errorf("unexpected data reply %d", cmd)
	}
}

// freeData asks the device to release its transfer buffer (CMD_FREE_DATA).
// Read-side housekeeping only; best effort.
func (c *Client) freeData() {
	_, _, _ = c.sendCommand(cmdFreeData, nil, c.ConnTimeout)
}

// ---------------------------------------------------------------------------
// Wire codec (framing, checksum, send/receive)
// ---------------------------------------------------------------------------

// createChecksum replicates pyzk __create_checksum: 16-bit little-endian
// ones-complement sum (mod USHRT_MAX) over the packet with the checksum field
// zeroed, then bitwise complement.
func createChecksum(p []byte) uint16 {
	var sum int64
	for len(p) > 1 {
		sum += int64(binary.LittleEndian.Uint16(p))
		p = p[2:]
		if sum > ushrtMax {
			sum -= ushrtMax
		}
	}
	if len(p) == 1 {
		sum += int64(p[0])
	}
	for sum > ushrtMax {
		sum -= ushrtMax
	}
	sum = ^sum
	for sum < 0 {
		sum += ushrtMax
	}
	return uint16(sum)
}

// buildPacket replicates pyzk __create_header + __create_tcp_top: the checksum
// is computed with the CURRENT reply id, then the packet is emitted with
// reply id + 1 (pyzk quirk, kept for fidelity), wrapped in the 0x5050827D TCP
// top header.
func buildPacket(command, sessionID, replyID uint16, data []byte) []byte {
	inner := make([]byte, 8+len(data))
	binary.LittleEndian.PutUint16(inner[0:2], command)
	// checksum field left zero for computation
	binary.LittleEndian.PutUint16(inner[4:6], sessionID)
	binary.LittleEndian.PutUint16(inner[6:8], replyID)
	copy(inner[8:], data)
	sum := createChecksum(inner)

	sentReply := int(replyID) + 1
	if sentReply >= ushrtMax {
		sentReply -= ushrtMax
	}
	binary.LittleEndian.PutUint16(inner[2:4], sum)
	binary.LittleEndian.PutUint16(inner[6:8], uint16(sentReply))

	packet := make([]byte, 8+len(inner))
	binary.LittleEndian.PutUint16(packet[0:2], machinePrepareData1)
	binary.LittleEndian.PutUint16(packet[2:4], machinePrepareData2)
	binary.LittleEndian.PutUint32(packet[4:8], uint32(len(inner)))
	copy(packet[8:], inner)
	return packet
}

// sendCommand writes one framed command and reads one framed reply. It keeps
// session/reply-id bookkeeping the same way pyzk does.
func (c *Client) sendCommand(command uint16, data []byte, readTimeout time.Duration) (respCmd uint16, respData []byte, err error) {
	if c.conn == nil {
		return 0, nil, fmt.Errorf("not connected")
	}

	packet := buildPacket(command, c.sessionID, c.replyID, data)

	_ = c.conn.SetWriteDeadline(time.Now().Add(c.ConnTimeout))
	if _, err := c.conn.Write(packet); err != nil {
		return 0, nil, fmt.Errorf("send command %d: %w", command, err)
	}

	respCmd, respData, err = c.readFrame(readTimeout)
	if err != nil {
		return 0, nil, fmt.Errorf("reply to command %d: %w", command, err)
	}
	if command == cmdConnect {
		c.sessionID = c.lastSession
	}
	return respCmd, respData, nil
}

// readFrame reads one full TCP-framed packet: 8-byte top header
// (0x5050827D + length) then command/checksum/session/reply + payload.
func (c *Client) readFrame(timeout time.Duration) (uint16, []byte, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))

	top := make([]byte, 8)
	if _, err := io.ReadFull(c.conn, top); err != nil {
		return 0, nil, fmt.Errorf("read frame header: %w", err)
	}
	if binary.LittleEndian.Uint16(top[0:2]) != machinePrepareData1 ||
		binary.LittleEndian.Uint16(top[2:4]) != machinePrepareData2 {
		return 0, nil, fmt.Errorf("invalid TCP header magic % x", top[:4])
	}
	size := binary.LittleEndian.Uint32(top[4:8])
	if size < 8 {
		return 0, nil, fmt.Errorf("frame too short: %d", size)
	}
	if size > 8*1024*1024 {
		return 0, nil, fmt.Errorf("frame unreasonably large: %d", size)
	}

	body := make([]byte, size)
	if _, err := io.ReadFull(c.conn, body); err != nil {
		return 0, nil, fmt.Errorf("read frame body: %w", err)
	}

	cmd := binary.LittleEndian.Uint16(body[0:2])
	c.lastSession = binary.LittleEndian.Uint16(body[4:6])
	c.replyID = binary.LittleEndian.Uint16(body[6:8])
	return cmd, body[8:], nil
}

// makeCommKey replicates pyzk make_commkey: reverse the key bits, add the
// session id, XOR with "ZKSO", swap 16-bit halves, then XOR with the ticks
// byte (default 50).
func makeCommKey(key, sessionID uint32, ticks byte) []byte {
	var k uint32
	for i := 0; i < 32; i++ {
		if key&(1<<uint(i)) != 0 {
			k = k<<1 | 1
		} else {
			k = k << 1
		}
	}
	k += sessionID

	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], k)
	b[0] ^= 'Z'
	b[1] ^= 'K'
	b[2] ^= 'S'
	b[3] ^= 'O'

	// swap the two 16-bit halves
	b[0], b[1], b[2], b[3] = b[2], b[3], b[0], b[1]

	b[0] ^= ticks
	b[1] ^= ticks
	b[3] ^= ticks
	b[2] = ticks
	return b[:]
}

// ---------------------------------------------------------------------------
// Attendance record decoding
// ---------------------------------------------------------------------------

// decodeTime replicates pyzk __decode_time: seconds encoded on top of
// ((year-2000)*12*31 + (month-1)*31 + (day-1))*86400 + h*3600 + m*60 + s.
// The result is the device's wall clock, expressed in the local timezone
// (consistent with how the SOAP client's parsed timestamps are consumed).
func decodeTime(t uint32) time.Time {
	second := int(t % 60)
	t /= 60
	minute := int(t % 60)
	t /= 60
	hour := int(t % 24)
	t /= 24
	day := int(t%31) + 1
	t /= 31
	month := int(t%12) + 1
	t /= 12
	year := int(t) + 2000
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, time.Local)
}

// parseAttendanceData strips the 4-byte total-size prefix and decodes the
// 40-byte TCP records: uid(2) user_id char[24] status(1) timestamp(4)
// punch(1) reserved(8). NIK comes from user_id up to the first NUL.
func parseAttendanceData(raw []byte) ([]Record, error) {
	records := []Record{}
	if len(raw) < 4 {
		return records, nil
	}
	body := raw[4:]
	if total := int(binary.LittleEndian.Uint32(raw[:4])); total <= len(body) && total >= 0 {
		body = body[:total]
	}
	if len(body)%attRecordSize != 0 {
		return nil, fmt.Errorf("attendance payload %d bytes is not a multiple of %d", len(body), attRecordSize)
	}

	for off := 0; off+attRecordSize <= len(body); off += attRecordSize {
		rec := body[off : off+attRecordSize]
		userID := rec[2:26]
		nik := ""
		for i, ch := range userID {
			if ch == 0 {
				nik = string(userID[:i])
				break
			}
			if i == len(userID)-1 {
				nik = string(userID)
			}
		}
		status := int(rec[26])
		ts := decodeTime(binary.LittleEndian.Uint32(rec[27:31]))
		if nik == "" {
			continue
		}
		records = append(records, Record{NIK: nik, Timestamp: ts, Status: status})
	}
	return records, nil
}
