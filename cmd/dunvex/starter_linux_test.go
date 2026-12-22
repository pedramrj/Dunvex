package main

import (
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pgtest"
)

// An installation goes on when its connection breaks, and the owner runs the
// command again at once: the second one waits, and no protocol is there twice.
func TestSetupsTakeTurns(t *testing.T) {
	was := goodSite
	t.Cleanup(func() { goodSite = was })
	home := t.TempDir()
	t.Setenv("DUNVEX_DB", pgtest.DSN(t))
	st, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("host", "vpn.example.com")

	making, goOn := make(chan bool, 8), make(chan bool)
	goodSite = func(string) bool {
		making <- true
		<-goOn
		return true
	}
	over := make(chan error, 2)
	for range 2 {
		go func() { over <- setup(home, []string{"-no-cores"}) }()
	}
	<-making
	select {
	case <-making:
		t.Error("both make their protocols at once")
	case err := <-over:
		t.Errorf("one is over before the other: %v", err)
	case <-time.After(time.Second):
	}
	close(goOn)
	for range 2 {
		if err := <-over; err != nil {
			t.Error(err)
		}
	}
	list, _ := st.Inbounds()
	there := map[string]bool{}
	for _, in := range list {
		if there[in.Preset] {
			t.Errorf("%s is there twice", in.Preset)
		}
		there[in.Preset] = true
	}
	if len(list) < 3 {
		t.Errorf("only %d protocols", len(list))
	}
}
