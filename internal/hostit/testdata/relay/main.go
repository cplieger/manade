// Command relay listens on the socket its second argument names and joins
// each connection to the socket its first one names.
package main

import (
	"io"
	"log"
	"net"
	"os"
)

func main() {
	ln, err := net.Listen("unix", os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go join(c, os.Args[1])
	}
}

// join copies both ways until either side closes, then closes both.
func join(c net.Conn, to string) {
	defer func() { _ = c.Close() }()
	s, err := net.Dial("unix", to)
	if err != nil {
		log.Print(err)
		return
	}
	defer func() { _ = s.Close() }()
	done := make(chan struct{}, 2)
	copyTo := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		done <- struct{}{}
	}
	go copyTo(s, c)
	go copyTo(c, s)
	<-done
}
