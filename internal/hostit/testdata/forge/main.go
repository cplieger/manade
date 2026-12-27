// Command forge sends UDP packets under other machines' addresses, as a job
// with a raw socket can: from the private address lan to public, which
// opens a connection between the two, then its answer from public to lan.
//
//	forge <lan ip:port> <public ip:port>
package main

import (
	"encoding/binary"
	"log"
	"net/netip"
	"os"
	"syscall"
	"time"
)

func main() {
	lan, public := netip.MustParseAddrPort(os.Args[1]), netip.MustParseAddrPort(os.Args[2])
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_RAW, syscall.IPPROTO_RAW)
	if err != nil {
		log.Fatal(err)
	}
	for range 5 {
		send(fd, lan, public)
		time.Sleep(200 * time.Millisecond)
		send(fd, public, lan)
		time.Sleep(200 * time.Millisecond)
	}
}

// send writes one datagram from src to dst; the kernel fills in the IP
// header's length and checksum (raw(7)), and UDP over IPv4 needs none.
func send(fd int, src, dst netip.AddrPort) {
	const payload = "forged"
	b := []byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, syscall.IPPROTO_UDP, 0, 0}
	b = append(append(b, src.Addr().AsSlice()...), dst.Addr().AsSlice()...)
	b = binary.BigEndian.AppendUint16(b, src.Port())
	b = binary.BigEndian.AppendUint16(b, dst.Port())
	b = binary.BigEndian.AppendUint16(b, uint16(8+len(payload)))
	b = append(append(b, 0, 0), payload...)
	if err := syscall.Sendto(fd, b, 0, &syscall.SockaddrInet4{Addr: dst.Addr().As4()}); err != nil {
		log.Fatalf("from %s to %s: %v", src, dst, err)
	}
}
