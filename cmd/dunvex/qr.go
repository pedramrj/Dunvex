package main

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

const quiet = 2 // light modules around a QR code

// qrLines draws a scannable QR code with half blocks (two modules per line).
func qrLines(text string) []string {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return []string{"(QR: " + err.Error() + ")"}
	}
	return drawQR(c)
}

// qrFor is the QR code of a text where w columns and h rows are free: the one of
// qrLines, or else one that repairs less damage and is smaller. Without room for
// either it is nil, and wide and high are what the smaller one takes.
func qrFor(text string, w, h int) (code []string, wide, high int) {
	for _, level := range []qr.Level{qr.M, qr.L} {
		c, err := qr.Encode(text, level)
		if err != nil {
			return []string{"(QR: " + err.Error() + ")"}, 0, 1
		}
		wide = c.Size + 2*quiet
		if high = (wide + 1) / 2; wide <= w && high <= h {
			return drawQR(c), wide, high
		}
	}
	return nil, wide, high
}

func drawQR(c *qr.Code) []string {
	n := c.Size
	dark := func(x, y int) bool { return x >= 0 && y >= 0 && x < n && y < n && c.Black(x, y) }
	out := []string{}
	for y := -quiet; y < n+quiet; y += 2 {
		var b strings.Builder
		for x := -quiet; x < n+quiet; x++ {
			fg, bg := 231, 231
			if dark(x, y) {
				fg = 16
			}
			if dark(x, y+1) {
				bg = 16
			}
			fmt.Fprintf(&b, "\x1b[38;5;%d;48;5;%dm▀", fg, bg)
		}
		b.WriteString("\x1b[0m")
		out = append(out, b.String())
	}
	return out
}

func printQR(text, indent string) error {
	for _, l := range qrLines(text) {
		fmt.Println(indent + l)
	}
	return nil
}
