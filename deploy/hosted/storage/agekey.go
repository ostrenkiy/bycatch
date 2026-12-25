package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"strings"
)

// newKey makes a key for age (https://age-encryption.org), as age-keygen does: an X25519 key, written
// in Bech32. Made here, so that nobody has to install age on the computer where it is kept.
func newKey() (secret, public string, err error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return strings.ToUpper(bech32("age-secret-key-", k.Bytes())), bech32("age", k.PublicKey().Bytes()), nil
}

// bech32 writes bytes as BIP 173 says, without its limit on the length.
func bech32(prefix string, data []byte) string {
	const letters = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	var five []byte
	var acc, bits uint
	for _, b := range data {
		acc, bits = acc<<8|uint(b), bits+8
		for bits >= 5 {
			bits -= 5
			five = append(five, byte(acc>>bits&31))
		}
	}
	if bits > 0 {
		five = append(five, byte(acc<<(5-bits)&31))
	}
	var spread []byte
	for _, c := range []byte(prefix) {
		spread = append(spread, c>>5)
	}
	spread = append(spread, 0)
	for _, c := range []byte(prefix) {
		spread = append(spread, c&31)
	}
	check := polymod(append(append(spread, five...), make([]byte, 6)...)) ^ 1
	var out strings.Builder
	out.WriteString(prefix + "1")
	for _, v := range five {
		out.WriteByte(letters[v])
	}
	for i := range 6 {
		out.WriteByte(letters[check>>(5*(5-i))&31])
	}
	return out.String()
}

func polymod(values []byte) uint32 {
	sum := uint32(1)
	for _, v := range values {
		top := sum >> 25
		sum = sum&0x1ffffff<<5 ^ uint32(v)
		for i, g := range [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3} {
			if top>>i&1 == 1 {
				sum ^= g
			}
		}
	}
	return sum
}
