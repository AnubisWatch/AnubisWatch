package probe

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
)

// Database handshakes for the tcp check (tcp.protocol). They need no
// credentials and run no query: they prove the server speaks its protocol.
//
// PostgreSQL answers an SSLRequest with one byte, which is a complete exchange
// that the server does not count as a failed connection.
//
// MySQL greets first. Closing after the greeting would count against the
// server's max_connect_errors for the probing host and eventually get that
// host blocked, so the check also answers the greeting with a login for a
// throwaway user and no password. "Access denied" is a finished authentication
// attempt, which MySQL does not count; it is the same trick HAProxy's
// mysql-check uses.

const (
	protocolPostgres = "postgres"
	protocolMySQL    = "mysql"

	// mysqlProbeUser is the throwaway account name sent to MySQL. It is never
	// expected to exist.
	mysqlProbeUser = "anubis_probe"

	// maxMySQLPacket caps what is read for one handshake packet.
	maxMySQLPacket = 4096
)

// validTCPProtocol reports whether name is a supported tcp.protocol.
func validTCPProtocol(name string) bool {
	return name == protocolPostgres || name == protocolMySQL
}

// runTCPProtocol runs the named handshake on conn. ok is true when the server
// answered like a healthy instance; detail is a short human description either
// way (for example the MySQL server version).
func runTCPProtocol(conn net.Conn, name string) (ok bool, detail string) {
	switch name {
	case protocolPostgres:
		return postgresHandshake(conn)
	case protocolMySQL:
		return mysqlHandshake(conn)
	}
	return false, fmt.Sprintf("unknown protocol %q", name)
}

func postgresHandshake(conn net.Conn) (bool, string) {
	// Length 8, request code 80877103 (1234, 5679).
	if _, err := conn.Write([]byte{0, 0, 0, 8, 4, 210, 22, 47}); err != nil {
		return false, fmt.Sprintf("PostgreSQL SSLRequest failed: %s", err)
	}
	var answer [1]byte
	if _, err := io.ReadFull(conn, answer[:]); err != nil {
		return false, fmt.Sprintf("PostgreSQL did not answer: %s", err)
	}
	switch answer[0] {
	case 'S':
		return true, "PostgreSQL answered (TLS offered)"
	case 'N':
		return true, "PostgreSQL answered (TLS not offered)"
	case 'E':
		return false, "PostgreSQL answered with an error response"
	}
	return false, fmt.Sprintf("not a PostgreSQL server (answered 0x%02x)", answer[0])
}

// readMySQLPacket reads one packet and returns its sequence id and payload.
func readMySQLPacket(conn net.Conn) (byte, []byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return 0, nil, err
	}
	size := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	if size == 0 || size > maxMySQLPacket {
		return 0, nil, fmt.Errorf("unexpected packet length %d", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return 0, nil, err
	}
	return header[3], payload, nil
}

// mysqlError decodes an ERR packet payload (first byte 0xFF).
func mysqlError(payload []byte) (uint16, string) {
	if len(payload) < 3 {
		return 0, "malformed error packet"
	}
	code := binary.LittleEndian.Uint16(payload[1:3])
	msg := payload[3:]
	if len(msg) >= 6 && msg[0] == '#' {
		msg = msg[6:] // skip the '#' and the 5-character SQL state
	}
	return code, strings.TrimSpace(string(msg))
}

func mysqlHandshake(conn net.Conn) (bool, string) {
	seq, greeting, err := readMySQLPacket(conn)
	if err != nil {
		return false, fmt.Sprintf("MySQL did not greet: %s", err)
	}
	if greeting[0] == 0xff {
		code, msg := mysqlError(greeting)
		return false, fmt.Sprintf("MySQL refused the connection (error %d: %s)", code, msg)
	}
	if greeting[0] != 10 {
		return false, fmt.Sprintf("not a MySQL server (protocol byte %d)", greeting[0])
	}
	version := string(greeting[1:])
	if end := strings.IndexByte(version, 0); end >= 0 {
		version = version[:end]
	}

	const (
		clientProtocol41        = 0x00000200
		clientSecureConn        = 0x00008000
		clientPluginAuth        = 0x00080000
		utf8GeneralCI           = 0x21
		maxPacketSize    uint32 = 1 << 24
	)
	var resp []byte
	resp = binary.LittleEndian.AppendUint32(resp, clientProtocol41|clientSecureConn|clientPluginAuth)
	resp = binary.LittleEndian.AppendUint32(resp, maxPacketSize)
	resp = append(resp, utf8GeneralCI)
	resp = append(resp, make([]byte, 23)...)
	resp = append(resp, mysqlProbeUser...)
	resp = append(resp, 0, 0) // end of user name, empty auth response
	resp = append(resp, "mysql_native_password"...)
	resp = append(resp, 0)

	packet := []byte{byte(len(resp)), byte(len(resp) >> 8), byte(len(resp) >> 16), seq + 1}
	if _, err := conn.Write(append(packet, resp...)); err != nil {
		return false, fmt.Sprintf("MySQL login failed to send: %s", err)
	}
	_, reply, err := readMySQLPacket(conn)
	if err != nil {
		return false, fmt.Sprintf("MySQL did not answer the login: %s", err)
	}
	switch reply[0] {
	case 0x00, 0x01, 0xfe: // OK, or the server moved on to an auth exchange
		return true, "MySQL " + version
	case 0xff:
		code, msg := mysqlError(reply)
		switch code {
		case 1045, 1044, 1698: // access denied: authentication ran to its end
			return true, "MySQL " + version
		}
		return false, fmt.Sprintf("MySQL %s refused the login (error %d: %s)", version, code, msg)
	}
	return false, fmt.Sprintf("MySQL %s sent an unexpected reply (0x%02x)", version, reply[0])
}
