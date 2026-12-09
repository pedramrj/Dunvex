package protocol

// IsVelox reports whether a preset is the Dunvex app's Velox user inbound — the
// phone app's own multi-carrier transport, authenticated per user with a
// userKey. It carries no classic share link; the app reads it from the
// entry-data (the server's veloxEntryFor), so Link returns "" for it.
func IsVelox(p *Preset) bool { return p != nil && p.Engine == "velox" }
