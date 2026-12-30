//go:build !pin_openssl

package main

import "golang.org/x/crypto/scrypt"

func pinScrypt(input, salt []byte) ([]byte, error) {
	return scrypt.Key(input, salt, pinN, pinR, pinP, pinBytes)
}
