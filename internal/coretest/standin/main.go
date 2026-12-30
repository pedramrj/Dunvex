// Command standin is what the tests run in the place of a core, of a new
// Dunvex or of pg_dump. The end of its own file says what it is: a version and
// a fault (see the package coretest).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const mark = "\n|a program of the test|"

func main() {
	self, _ := os.Executable()
	name := strings.TrimSuffix(filepath.Base(self), ".exe")
	version, fault := read(self)
	args := os.Args[1:]
	switch {
	case strings.HasPrefix(name, "dunvex"):
		os.Exit(dunvex(version, fault, args))
	case name == "pg_dump":
		if fault != "" {
			fmt.Fprintln(os.Stderr, "pg_dump: error:", fault)
			os.Exit(1)
		}
		os.Exit(dump(args))
	}
	os.Exit(core(name, version, fault, args))
}

func read(path string) (version, fault string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	end := make([]byte, 200)
	n := 0
	if st, err := f.Stat(); err == nil {
		n, _ = f.ReadAt(end, max(0, st.Size()-int64(len(end))))
	}
	_, said, _ := strings.Cut(string(end[:n]), mark)
	version, fault, _ = strings.Cut(said, "|")
	return version, fault
}

// dunvex says its version, and gets its cores ready.
func dunvex(version, fault string, args []string) int {
	switch {
	case slices.Equal(args, []string{"version"}):
		fmt.Println("Dunvex", version, "by Pedram")
	case fault == "slow":
		time.Sleep(10 * time.Minute)
	case fault != "":
		fmt.Println(fault)
		return 1
	}
	return 0
}

// dump writes a file that looks like a copy of a database.
func dump(args []string) int {
	for i, a := range args {
		if a == "-f" && i+1 < len(args) || strings.HasPrefix(a, "--file=") {
			file := strings.TrimPrefix(a, "--file=")
			if a == "-f" {
				file = args[i+1]
			}
			if err := os.WriteFile(file, []byte("PGDMP"), 0o600); err != nil {
				fmt.Println(err)
				return 1
			}
			return 0
		}
	}
	return 1
}

// core says the core's version, or takes a config and runs until it is
// stopped. It refuses a config with a field "bad", and one that needs a list
// which does not lie beside its own data.
func core(name, version, fault string, args []string) int {
	last := ""
	if len(args) > 0 {
		last = args[len(args)-1]
	}
	if last == "version" || last == "--version" {
		switch name {
		case "xray":
			fmt.Printf("Xray %s (Xray, Penetrates Everything.)\n", version)
		case "sing-box":
			fmt.Printf("sing-box version %s\n\nTags: with_quic,with_v2ray_api\n", version)
		case "cloudflared":
			fmt.Printf("cloudflared version %s (built 2026-11-20)\n", version)
		default:
			fmt.Println(version)
		}
		return 0
	}
	cfg, err := os.ReadFile(last)
	switch {
	case err != nil && (name == "xray" || name == "sing-box"):
		fmt.Println(err)
		return 1
	case strings.Contains(string(cfg), `"bad":`), fault == "refuses":
		fmt.Println("Failed to start: main: failed to load config files")
		return 1
	case strings.Contains(string(cfg), "ext:dunvex-guard.dat"):
		if _, err := os.Stat(filepath.Join(os.Getenv("XRAY_LOCATION_ASSET"), "dunvex-guard.dat")); err != nil {
			fmt.Println(err)
			return 1
		}
	}
	if slices.Contains(args, "check") || slices.Contains(args, "-test") {
		return 0
	}
	switch fault {
	case "dies":
		fmt.Println("panic: runtime error: invalid memory address")
		return 2
	case "no port":
		fmt.Println("Failed to start: listen tcp 0.0.0.0:443: bind: address already in use")
		return 23
	}
	time.Sleep(10 * time.Minute)
	return 0
}
