package main

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand"
	"net"
	"net/netip"
	"strings"
	"time"
)

// This file asks a DNS server directly. Go's own resolver can be pointed at
// another server too, but it looks in the hosts file first, so it can't give a
// second opinion about a name that is blocked there.

const (
	typeA    = 1
	typeAAAA = 28
)

var (
	errNoSuchName = errors.New("the name doesn't exist")
	errBadAnswer  = errors.New("the DNS server gave an unreadable answer")
)

// askPublic asks all the public servers and returns the first useful answer.
func askPublic(ctx context.Context, name string) ([]netip.Addr, error) {
	type answer struct {
		addresses []netip.Addr
		err       error
	}
	answers := make(chan answer, len(publicServers))
	for _, server := range publicServers {
		go func(server string) {
			addresses, err := askServer(ctx, server, name)
			answers <- answer{addresses, err}
		}(server)
	}
	var last answer
	for range publicServers {
		one := <-answers
		if one.err == nil || errors.Is(one.err, errNoSuchName) {
			return one.addresses, one.err
		}
		last = one
	}
	return nil, last.err
}

func askServer(ctx context.Context, server, name string) ([]netip.Addr, error) {
	addresses, err := askType(ctx, server, name, typeA)
	if err == nil && len(addresses) == 0 {
		return askType(ctx, server, name, typeAAAA)
	}
	return addresses, err
}

func askType(ctx context.Context, server, name string, kind uint16) ([]netip.Addr, error) {
	id := uint16(rand.Intn(1 << 16))
	question, err := dnsQuestion(id, name, kind)
	if err != nil {
		return nil, err
	}
	conn, err := new(net.Dialer).DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// UDP messages can get lost, so ask up to three times.
	buffer := make([]byte, 4096)
	for try := 0; try < 3; try++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if _, err = conn.Write(question); err != nil {
			return nil, err
		}
		conn.SetReadDeadline(time.Now().Add(1200 * time.Millisecond))
		var n int
		if n, err = conn.Read(buffer); err == nil {
			return readAnswer(buffer[:n], id, kind)
		}
	}
	return nil, err
}

func dnsQuestion(id uint16, name string, kind uint16) ([]byte, error) {
	message := binary.BigEndian.AppendUint16(nil, id)
	message = append(message, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0) // one question, please look it up
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if label == "" || len(label) > 63 {
			return nil, errNoSuchName
		}
		message = append(message, byte(len(label)))
		message = append(message, label...)
	}
	message = append(message, 0)
	message = binary.BigEndian.AppendUint16(message, kind)
	return binary.BigEndian.AppendUint16(message, 1), nil // 1 is the internet
}

func readAnswer(message []byte, id, kind uint16) ([]netip.Addr, error) {
	if len(message) < 12 || binary.BigEndian.Uint16(message) != id || message[2]&0x80 == 0 {
		return nil, errBadAnswer
	}
	switch message[3] & 0x0F {
	case 0:
	case 3:
		return nil, errNoSuchName
	default:
		return nil, errBadAnswer
	}
	questions := int(binary.BigEndian.Uint16(message[4:]))
	records := int(binary.BigEndian.Uint16(message[6:]))
	at := 12
	for ; questions > 0; questions-- {
		if at = skipName(message, at); at < 0 || at+4 > len(message) {
			return nil, errBadAnswer
		}
		at += 4
	}
	var addresses []netip.Addr
	for ; records > 0; records-- {
		if at = skipName(message, at); at < 0 || at+10 > len(message) {
			return nil, errBadAnswer
		}
		found := binary.BigEndian.Uint16(message[at:])
		size := int(binary.BigEndian.Uint16(message[at+8:]))
		at += 10
		if at+size > len(message) {
			return nil, errBadAnswer
		}
		if found == kind {
			if address, ok := netip.AddrFromSlice(message[at : at+size]); ok {
				addresses = append(addresses, address)
			}
		}
		at += size
	}
	return addresses, nil
}

// skipName returns the position after a name, or -1 if it is damaged. A name
// ends with a zero, or with two bytes that point to where the rest of it is.
func skipName(message []byte, at int) int {
	for at < len(message) {
		length := int(message[at])
		switch {
		case length == 0:
			return at + 1
		case length >= 0xC0:
			return at + 2
		}
		at += 1 + length
	}
	return -1
}
