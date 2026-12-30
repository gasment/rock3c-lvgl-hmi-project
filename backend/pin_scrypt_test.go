package main

import (
	"encoding/hex"
	"testing"

	"golang.org/x/crypto/scrypt"
)

func TestPINScryptCompatibility(t *testing.T) {
	g := &gateway{data: t.TempDir()}
	for _, tc := range []struct{ pin, salt string }{
		{"0123", "00112233445566778899aabbccddeeff"},
		{"197352", "fedcba98765432100123456789abcdef"},
		{"000123456789", "00000102030405060708090a0b0c0d0e"},
	} {
		salt, err := hex.DecodeString(tc.salt)
		if err != nil {
			t.Fatal(err)
		}
		// Use the original Go implementation and fixed historical parameters.
		key, err := scrypt.Key([]byte(tc.pin), salt, 32768, 8, 3, 32)
		if err != nil {
			t.Fatal(err)
		}
		a := account{Salt: tc.salt, Hash: hex.EncodeToString(key)}
		if err := writeJSON(g.pinFile("compat"), a); err != nil {
			t.Fatal(err)
		}
		if !g.verifyPIN("compat", tc.pin, len(tc.pin)) {
			t.Fatalf("old %d-digit PIN rejected", len(tc.pin))
		}
	}
	if g.verifyPIN("compat", "000123456788", 12) {
		t.Fatal("incorrect PIN accepted")
	}
	if _, err := derivePIN("0123", "invalid"); err == nil {
		t.Fatal("invalid salt accepted")
	}
}
