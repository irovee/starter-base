package realtime

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
)

const websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

var ErrUpgradeRequired = errors.New("websocket upgrade required")

func UpgradeRequested(r *http.Request) bool {
	if r == nil {
		return false
	}
	return headerContains(r.Header.Get("Connection"), "upgrade") && strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func ServeWebSocket(ctx context.Context, w http.ResponseWriter, r *http.Request, conn *Connection, registry *Registry) error {
	if conn == nil || registry == nil {
		return ErrMissingScope
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if !UpgradeRequested(r) || key == "" {
		return ErrUpgradeRequired
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return ErrUpgradeRequired
	}
	raw, rw, err := hijacker.Hijack()
	if err != nil {
		return err
	}
	defer registry.Unregister(conn.ID)
	defer raw.Close()

	if _, err := rw.WriteString("HTTP/1.1 101 Switching Protocols\r\n"); err != nil {
		return err
	}
	if _, err := rw.WriteString("Upgrade: websocket\r\n"); err != nil {
		return err
	}
	if _, err := rw.WriteString("Connection: Upgrade\r\n"); err != nil {
		return err
	}
	if _, err := rw.WriteString("Sec-WebSocket-Accept: " + websocketAccept(key) + "\r\n\r\n"); err != nil {
		return err
	}
	if err := rw.Flush(); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			_ = writeCloseFrame(raw)
			return nil
		case env, ok := <-conn.Messages():
			if !ok {
				_ = writeCloseFrame(raw)
				return nil
			}
			payload, err := json.Marshal(env)
			if err != nil {
				return err
			}
			if err := writeTextFrame(raw, payload); err != nil {
				return err
			}
		}
	}
}

func websocketAccept(key string) string {
	sum := sha1.Sum([]byte(key + websocketGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func headerContains(value string, want string) bool {
	for _, part := range strings.Split(value, ",") {
		if strings.EqualFold(strings.TrimSpace(part), want) {
			return true
		}
	}
	return false
}

func writeTextFrame(conn net.Conn, payload []byte) error {
	return writeFrame(conn, 0x1, payload)
}

func writeCloseFrame(conn net.Conn) error {
	return writeFrame(conn, 0x8, nil)
}

func writeFrame(conn net.Conn, opcode byte, payload []byte) error {
	writer := bufio.NewWriter(conn)
	if err := writer.WriteByte(0x80 | opcode); err != nil {
		return err
	}
	length := len(payload)
	switch {
	case length < 126:
		if err := writer.WriteByte(byte(length)); err != nil {
			return err
		}
	case length <= 65535:
		if err := writer.WriteByte(126); err != nil {
			return err
		}
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(length))
		if _, err := writer.Write(b[:]); err != nil {
			return err
		}
	default:
		if err := writer.WriteByte(127); err != nil {
			return err
		}
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(length))
		if _, err := writer.Write(b[:]); err != nil {
			return err
		}
	}
	if _, err := writer.Write(payload); err != nil {
		return err
	}
	return writer.Flush()
}
