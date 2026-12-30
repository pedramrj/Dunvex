package selfupdate

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// unit is the service that install.sh writes, for a panel as for a server, and
// reload has systemd read it again. Tests have their own.
var (
	unit   = "/etc/systemd/system/dunvex.service"
	reload = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
	}
)

const noLimit = `# From Dunvex: after five starts within ten seconds systemd would start it no
# more, and a version that goes back to the one before it needs them.
[Unit]
StartLimitIntervalSec=0
`

var startLimit = regexp.MustCompile(`(?m)^\s*StartLimitInterval(Sec)?\s*=`)

// neverRefuse takes systemd's limit of starts off a service that was installed
// before install.sh did so. A limit that somebody has set himself stays.
func neverRefuse() {
	own, _ := filepath.Glob(unit + ".d/*.conf")
	for _, file := range append(own, unit) {
		b, err := os.ReadFile(file)
		if file == unit && err != nil || startLimit.Match(b) {
			return
		}
	}
	err := os.MkdirAll(unit+".d", 0o755)
	if err == nil {
		err = writeFile(filepath.Join(unit+".d", "starts.conf"), strings.NewReader(noLimit), 0o644)
	}
	if err == nil {
		err = reload()
	}
	if err != nil {
		log.Printf("update: systemd keeps its limit of starts: %v", err)
	}
}
