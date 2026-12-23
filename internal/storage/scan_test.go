package storage

import (
	"io"
	"net"
	"testing"
)

func TestScan(t *testing.T) {
	for response, want := range map[string]error{"stream: OK\x00": nil, "stream: example FOUND\x00": ErrInfected, "error": ErrScanner} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			c, e := l.Accept()
			if e != nil {
				return
			}
			defer func() { _ = c.Close() }()
			frame := make([]byte, 20)
			if _, e = io.ReadFull(c, frame); e == nil && string(frame) == "zINSTREAM\x00\x00\x00\x00\x02hi\x00\x00\x00\x00" {
				_, _ = io.WriteString(c, response)
			}
		}()
		got := Scan(t.Context(), l.Addr().String(), []byte("hi"))
		_ = l.Close()
		if got != want {
			t.Fatal(got)
		}
	}
}
