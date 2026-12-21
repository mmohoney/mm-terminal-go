package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type Conn struct {
	raw net.Conn
	rd  *bufio.Reader
	wm  sync.Mutex

	Idle time.Duration
}

func Dial(base string) (*Conn, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	host := u.Host
	d := &net.Dialer{Timeout: 20 * time.Second}
	var raw net.Conn
	if u.Scheme == "http" {
		raw, err = d.Dial("tcp", host)
	} else {
		if u.Port() == "" {
			host += ":443"
		}
		raw, err = tls.DialWithDialer(d, "tcp", host, &tls.Config{ServerName: u.Hostname(), NextProtos: []string{"http/1.1"}})
	}
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	k := base64.StdEncoding.EncodeToString(key)
	path := u.Path + "/api/v4/websocket"
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, u.Host, k)
	_ = raw.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err = raw.Write([]byte(req)); err != nil {
		raw.Close()
		return nil, err
	}
	rd := bufio.NewReader(raw)
	resp, err := http.ReadResponse(rd, nil)
	if err != nil {
		raw.Close()
		return nil, err
	}
	if resp.StatusCode != 101 {
		raw.Close()
		return nil, &StatusError{Code: resp.StatusCode}
	}
	sum := sha1.Sum([]byte(k + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		raw.Close()
		return nil, errors.New("bad handshake")
	}
	_ = raw.SetDeadline(time.Time{})
	return &Conn{raw: raw, rd: rd}, nil
}

type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("handshake status %d", e.Code) }

func (c *Conn) Close() { c.raw.Close() }

func (c *Conn) write(op byte, data []byte) error {
	c.wm.Lock()
	defer c.wm.Unlock()
	hdr := []byte{0x80 | op}
	n := len(data)
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n < 65536:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	hdr = append(hdr, mask...)
	body := make([]byte, n)
	for i := range data {
		body[i] = data[i] ^ mask[i%4]
	}
	_ = c.raw.SetWriteDeadline(time.Now().Add(20 * time.Second))
	_, err := c.raw.Write(append(hdr, body...))
	return err
}

func (c *Conn) WriteText(b []byte) error { return c.write(1, b) }

func (c *Conn) Read() ([]byte, error) {
	var msg []byte
	for {
		if c.Idle > 0 {
			_ = c.raw.SetReadDeadline(time.Now().Add(c.Idle))
		}
		var h [2]byte
		if _, err := io.ReadFull(c.rd, h[:]); err != nil {
			return nil, err
		}
		fin := h[0]&0x80 != 0
		op := h[0] & 0x0f
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(c.rd, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(c.rd, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > 16<<20 {
			return nil, errors.New("frame too large")
		}
		var mask [4]byte
		masked := h[1]&0x80 != 0
		if masked {
			if _, err := io.ReadFull(c.rd, mask[:]); err != nil {
				return nil, err
			}
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(c.rd, data); err != nil {
			return nil, err
		}
		if masked {
			for i := range data {
				data[i] ^= mask[i%4]
			}
		}
		switch op {
		case 8:
			return nil, io.EOF
		case 9:
			_ = c.write(10, data)
		case 10:
		case 0, 1, 2:
			if len(msg)+len(data) > 16<<20 {
				return nil, errors.New("message too large")
			}
			msg = append(msg, data...)
			if fin {
				return msg, nil
			}
		}
	}
}
