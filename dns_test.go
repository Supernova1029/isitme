package main

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// dnsServer answers every question with one record, or with an error code.
func dnsServer(t *testing.T, code byte, kind uint16, data []byte) string {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buffer := make([]byte, 512)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			reply := append([]byte(nil), buffer[:n]...)
			reply[2] |= 0x80
			reply[3] = code
			if code == 0 {
				reply[7] = 2
				alias := []byte{0xC0, 12, 0, 5, 0, 1, 0, 0, 0, 60, 0, 2, 0xC0, 12} // as sites with an alias do
				reply = append(reply, alias...)
				reply = append(reply, 0xC0, 12, 0, byte(kind), 0, 1, 0, 0, 0, 60, 0, byte(len(data)))
				reply = append(reply, data...)
			}
			conn.WriteTo(reply, from)
		}
	}()
	return conn.LocalAddr().String()
}

func TestAskServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := askServer(ctx, dnsServer(t, 0, typeA, []byte{93, 184, 215, 14}), "example.com")
	if err != nil || len(got) != 1 || got[0].String() != "93.184.215.14" {
		t.Errorf("IPv4: %v, %v", got, err)
	}
	six := net.ParseIP("2606:4700::1111")
	got, err = askServer(ctx, dnsServer(t, 0, typeAAAA, six), "example.com")
	if err != nil || len(got) != 1 || got[0].String() != "2606:4700::1111" {
		t.Errorf("only IPv6: %v, %v", got, err)
	}
	if _, err = askServer(ctx, dnsServer(t, 3, 0, nil), "example.com"); !errors.Is(err, errNoSuchName) {
		t.Errorf("no such name: %v", err)
	}
	if _, err = askServer(ctx, dnsServer(t, 2, 0, nil), "example.com"); err == nil || errors.Is(err, errNoSuchName) {
		t.Errorf("a broken server doesn't mean that the name is missing: %v", err)
	}
}

func FuzzReadAnswer(f *testing.F) {
	f.Add([]byte{0, 7, 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0, 1, 'a', 0, 0, 1, 0, 1, 0xC0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 1, 2, 3, 4})
	f.Fuzz(func(t *testing.T, message []byte) { readAnswer(message, 7, typeA) })
}
