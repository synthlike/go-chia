// Package chia has Chia's core types: coins, coin spends and spend
// bundles, and Program, a serialized CLVM value with helpers to build,
// inspect, curry and run it.
package chia

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// Bytes32 is a 32-byte hash, such as a coin ID or puzzle hash. Its text
// form is hex without a prefix; JSON uses "0x"-prefixed hex, as the Chia
// RPC does.
type Bytes32 [32]byte

// Bytes32FromHex parses 64 hex digits, with or without a 0x prefix.
func Bytes32FromHex(s string) (Bytes32, error) {
	var r Bytes32
	b, err := decodeHex(s)
	if err != nil {
		return r, err
	}
	if len(b) != 32 {
		return r, fmt.Errorf("chia: %d bytes, want 32", len(b))
	}
	copy(r[:], b)
	return r, nil
}

// MustBytes32 is Bytes32FromHex for constants: it panics on bad input.
func MustBytes32(s string) Bytes32 {
	b, err := Bytes32FromHex(s)
	if err != nil {
		panic(err)
	}
	return b
}

func (b Bytes32) String() string { return hex.EncodeToString(b[:]) }

// IsZero reports whether b is all zeros.
func (b Bytes32) IsZero() bool { return b == Bytes32{} }

func (b Bytes32) MarshalText() ([]byte, error) { return []byte("0x" + b.String()), nil }

func (b *Bytes32) UnmarshalText(text []byte) error {
	v, err := Bytes32FromHex(string(text))
	if err != nil {
		return err
	}
	*b = v
	return nil
}

// Bytes is a byte string that JSON encodes as "0x"-prefixed hex.
type Bytes []byte

func (b Bytes) String() string { return hex.EncodeToString(b) }

func (b Bytes) MarshalText() ([]byte, error) { return []byte("0x" + b.String()), nil }

func (b *Bytes) UnmarshalText(text []byte) error {
	v, err := decodeHex(string(text))
	if err != nil {
		return err
	}
	*b = v
	return nil
}

func decodeHex(s string) ([]byte, error) {
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("chia: bad hex: %w", err)
	}
	return b, nil
}
