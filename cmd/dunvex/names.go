package main

import (
	"log"

	"github.com/pedramrj/dunvex/internal/resolver"
)

// lookupPort starts the resolver the cores ask for names and returns its
// loopback port; 0 when they go on asking the system's: the owner wants it so,
// or it could not start.
func lookupPort() int {
	r, err := resolver.Start(log.Printf)
	if err != nil {
		log.Printf("DNS: names are looked up through the system's resolver: %v", err)
		return 0
	}
	if r == nil {
		return 0
	}
	return r.Port
}
