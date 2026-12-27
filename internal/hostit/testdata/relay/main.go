// Command relay listens on the socket its second argument names and joins
// each connection to the socket its first one names.
package main

import (
	"io"
	"log"
	"net"
	"os"
	"sync"
)

func main() {
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: os.Args[2], Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			log.Fatal(err)
		}
		go join(c, os.Args[1])
	}
}

// join copies both ways. A side that stops sending ends only its own
// direction, so what the other one still has under way arrives.
func join(c *net.UnixConn, to string) {
	defer func() { _ = c.Close() }()
	s, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: to, Net: "unix"})
	if err != nil {
		log.Print(err)
		return
	}
	defer func() { _ = s.Close() }()
	var wg sync.WaitGroup
	for _, way := range [][2]*net.UnixConn{{s, c}, {c, s}} {
		wg.Go(func() {
			_, _ = io.Copy(way[0], way[1])
			_ = way[0].CloseWrite()
		})
	}
	wg.Wait()
}
