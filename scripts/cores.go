// Package scripts hands the program the list of cores that belongs to it.
package scripts

import _ "embed"

// Cores is cores.lock: the exact version of every core, and the SHA-256 of
// each file that is fetched from its maker.
//
//go:embed cores.lock
var Cores string
