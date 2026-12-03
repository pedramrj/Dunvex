package coremgr

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// CloudflaredVersion is the cloudflared (Cloudflare Tunnel, by Cloudflare,
// Apache-2.0, github.com/cloudflare/cloudflared) that the tunnel entry network
// runs. Its builds are pinned by SHA-256, from the release's GitHub digests,
// so a changed file is refused even if the release were altered.
const CloudflaredVersion = "2026.11.2"

var cloudflaredSHA256 = map[string]string{
	"amd64": "56f13335143ec0e22772963290683a84a04114a35ec64cbc794a4d39ff9bb8cf",
	"arm64": "04a7b7f08bce85d56b26ffe1fdbfbb21a074495a363d16f0783c40e25b5c5281",
}

// InstallCloudflared downloads cloudflared into binDir.
func InstallCloudflared(binDir string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", fmt.Errorf("the tunnel's cloudflared runs on Linux servers only")
	}
	sum := cloudflaredSHA256[goarch()]
	if sum == "" {
		return "", fmt.Errorf("no cloudflared build for linux/%s", goarch())
	}
	name := "cloudflared-linux-" + goarch()
	data, err := download(asset{Name: name, URL: "https://github.com/cloudflare/cloudflared/releases/download/" + CloudflaredVersion + "/" + name,
		Digest: "sha256:" + sum})
	if err != nil {
		return "", err
	}
	os.MkdirAll(binDir, 0o755)
	if err := writeAtomic(filepath.Join(binDir, "cloudflared"), data, 0o755); err != nil {
		return "", err
	}
	return CloudflaredVersion, nil
}
