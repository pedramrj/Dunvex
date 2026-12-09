package store

import "testing"

// A Velox/Nox userKey set on a user must survive a save-and-reload, both when
// the user is first created and when the key is later rotated. The store keeps
// it verbatim (std base64 of 32 bytes); it is the per-user secret the phone
// app presents at the start of every stream.
func TestUserKeyRoundTrip(t *testing.T) {
	st := openTest(t)

	// std base64 of the 32 bytes 0x00..0x1f
	const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	u := &User{Name: "velox-user", UserKey: key}
	if err := st.CreateUser(u); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	got, err := st.UserByID(u.ID)
	if err != nil {
		t.Fatalf("UserByID: %v", err)
	}
	if got.UserKey != key {
		t.Fatalf("UserKey after create: got %q, want %q", got.UserKey, key)
	}

	// Rotating the key and saving must persist the new value.
	const rotated = "Hx4dHBsaGRgXFhUUExIREA8ODQwLCgkIBwYFBAMCAQA="
	got.UserKey = rotated
	if err := st.UpdateUser(got); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}
	again, err := st.UserByID(u.ID)
	if err != nil {
		t.Fatalf("UserByID after update: %v", err)
	}
	if again.UserKey != rotated {
		t.Fatalf("UserKey after update: got %q, want %q", again.UserKey, rotated)
	}
}
