package storage

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"time"
)

var ErrInfected = errors.New("unsafe upload")
var ErrScanner = errors.New("scanner unavailable")

func Scan(ctx context.Context, address string, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return ErrScanner
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return ErrScanner
	}
	if _, err = io.WriteString(conn, "zINSTREAM\x00"); err != nil {
		return ErrScanner
	}
	for len(b) > 0 {
		n := min(32768, len(b))
		if binary.Write(conn, binary.BigEndian, uint32(n)) != nil {
			return ErrScanner
		}
		if _, err = conn.Write(b[:n]); err != nil {
			return ErrScanner
		}
		b = b[n:]
	}
	if binary.Write(conn, binary.BigEndian, uint32(0)) != nil {
		return ErrScanner
	}
	reply, err := bufio.NewReader(io.LimitReader(conn, 4096)).ReadString(0)
	if err != nil {
		return ErrScanner
	}
	if reply == "stream: OK\x00" {
		return nil
	}
	if strings.HasSuffix(reply, " FOUND\x00") {
		return ErrInfected
	}
	return ErrScanner
}
