package api

import (
	"context"
	"encoding/binary"
	"hash/crc32"
	"net"
	"net/netip"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

const hdHomeRunDiscoveryPort = 65001

// SiliconDust IPv4 tuner discovery request, including its CRC.
var hdHomeRunDiscovery = [...]byte{0, 2, 0, 12, 1, 4, 0, 0, 0, 1, 2, 4, 255, 255, 255, 255, 0x4e, 0x50, 0x7f, 0x35}

func hdHomeRunDiscoveryReply(packet []byte) bool {
	if len(packet) < 8 || binary.BigEndian.Uint16(packet) != 3 ||
		int(binary.BigEndian.Uint16(packet[2:])) != len(packet)-8 ||
		crc32.ChecksumIEEE(packet[:len(packet)-4]) != binary.LittleEndian.Uint32(packet[len(packet)-4:]) {
		return false
	}
	data := packet[4 : len(packet)-4]
	var tuner, id bool
	for len(data) >= 2 {
		tag, size := data[0], int(data[1])
		data = data[2:]
		if size&128 != 0 {
			if len(data) == 0 {
				return false
			}
			size = (size & 127) | int(data[0])<<7
			data = data[1:]
		}
		if size > len(data) {
			return false
		}
		if size == 4 && tag == 1 {
			tuner = binary.BigEndian.Uint32(data) == 1
		}
		if size == 4 && tag == 2 {
			deviceID := binary.BigEndian.Uint32(data)
			id = deviceID != 0 && deviceID != 0xffffffff
		}
		data = data[size:]
	}
	return len(data) == 0 && tuner && id
}

func resolveHDHomeRun(ctx context.Context, requested netip.Addr) netip.Addr {
	if !requested.IsValid() {
		dns, cancel := context.WithTimeout(ctx, 1100*time.Millisecond)
		addresses, _ := net.DefaultResolver.LookupNetIP(dns, "ip4", config.DefaultHDHomeRunAddress)
		cancel()
		for _, ip := range addresses {
			if ip = resolveHDHomeRun(ctx, ip.Unmap()); ip.IsValid() {
				return ip
			}
		}
		return discoverHDHomeRun(ctx)
	}
	if !requested.Is4() || !requested.IsPrivate() {
		return netip.Addr{}
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp4", netip.AddrPortFrom(requested, hdHomeRunDiscoveryPort).String())
	if err != nil {
		return netip.Addr{}
	}
	defer conn.Close()
	wait, _ := ctx.Deadline()
	_ = conn.SetDeadline(wait)
	if _, err := conn.Write(hdHomeRunDiscovery[:]); err != nil {
		return netip.Addr{}
	}
	var packet [2048]byte
	n, err := conn.Read(packet[:])
	if err == nil && hdHomeRunDiscoveryReply(packet[:n]) {
		return requested
	}
	return netip.Addr{}
}

func discoverHDHomeRun(ctx context.Context) netip.Addr {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return netip.Addr{}
	}
	defer conn.Close()
	if enableUDPBroadcast(conn) != nil {
		return netip.Addr{}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	_, _ = conn.WriteToUDP(hdHomeRunDiscovery[:], &net.UDPAddr{IP: net.IPv4bcast, Port: hdHomeRunDiscoveryPort})
	var packet [2048]byte
	for ctx.Err() == nil {
		n, peer, err := conn.ReadFromUDPAddrPort(packet[:])
		if err != nil {
			break
		}
		ip := peer.Addr().Unmap()
		if peer.Port() == hdHomeRunDiscoveryPort && ip.Is4() && ip.IsPrivate() && hdHomeRunDiscoveryReply(packet[:n]) {
			return ip
		}
	}
	return netip.Addr{}
}
