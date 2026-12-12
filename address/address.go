// Package address converts between puzzle hashes and Chia addresses, which
// are bech32m (BIP-350) encodings such as xch1... on mainnet and txch1...
// on testnets.
package address

import (
	"errors"
	"fmt"
	"strings"

	"github.com/synthlike/go-chia/chia"
)

const charset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

const bech32mConst = 0x2bc830a3

// Encode is the address of puzzle hash ph with prefix, such as "xch".
func Encode(ph chia.Bytes32, prefix string) string { return EncodeBytes(prefix, ph[:]) }

// Decode reads an address, returning its prefix and puzzle hash.
func Decode(addr string) (prefix string, ph chia.Bytes32, err error) {
	prefix, b, err := DecodeBytes(addr)
	if err != nil {
		return "", ph, err
	}
	if len(b) != 32 {
		return "", ph, errors.New("address: does not hold a 32-byte puzzle hash")
	}
	copy(ph[:], b)
	return prefix, ph, nil
}

// EncodeBytes is the bech32m encoding of data with prefix. Unlike BIP-350
// it has no length limit, as chia's encoding of offers (offer1...).
func EncodeBytes(prefix string, data []byte) string {
	prefix = strings.ToLower(prefix)
	values := convertBits(data, 8, 5, true)
	values = append(values, checksum(prefix, values)...)
	var b strings.Builder
	b.Grow(len(prefix) + 1 + len(values))
	b.WriteString(prefix)
	b.WriteByte('1')
	for _, v := range values {
		b.WriteByte(charset[v])
	}
	return b.String()
}

// DecodeBytes reads a bech32m string of any length, returning its prefix
// and data. Surrounding white space is ignored, as chia's decoder does.
func DecodeBytes(s string) (prefix string, data []byte, err error) {
	s = strings.TrimSpace(s)
	var hasLower, hasUpper bool
	for i := range len(s) {
		c := s[i]
		if c < 33 || c > 126 {
			return "", nil, fmt.Errorf("address: bad character %q", c)
		}
		if c >= 'a' && c <= 'z' {
			hasLower = true
		} else if c >= 'A' && c <= 'Z' {
			hasUpper = true
		}
	}
	if hasLower && hasUpper {
		return "", nil, errors.New("address: mixed case")
	}
	if hasUpper {
		s = strings.ToLower(s)
	}
	sep := strings.LastIndexByte(s, '1')
	if sep < 1 || sep+7 > len(s) {
		return "", nil, errors.New("address: no separator or checksum")
	}
	prefix = s[:sep]
	values := make([]byte, 0, len(s)-sep-1)
	for i := sep + 1; i < len(s); i++ {
		idx := strings.IndexByte(charset, s[i])
		if idx < 0 {
			return "", nil, fmt.Errorf("address: bad character %q", s[i])
		}
		values = append(values, byte(idx))
	}
	if polymod(append(hrpExpand(prefix), values...)) != bech32mConst {
		return "", nil, errors.New("address: bad checksum")
	}
	data, ok := fromFiveBits(values[:len(values)-6])
	if !ok {
		return "", nil, errors.New("address: bad padding")
	}
	return prefix, data, nil
}

func polymod(values []byte) uint32 {
	gen := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	chk := uint32(1)
	for _, v := range values {
		top := chk >> 25
		chk = (chk&0x1ffffff)<<5 ^ uint32(v)
		for i := range 5 {
			if (top>>i)&1 == 1 {
				chk ^= gen[i]
			}
		}
	}
	return chk
}

func hrpExpand(hrp string) []byte {
	r := make([]byte, 0, 2*len(hrp)+1)
	for i := range len(hrp) {
		r = append(r, hrp[i]>>5)
	}
	r = append(r, 0)
	for i := range len(hrp) {
		r = append(r, hrp[i]&31)
	}
	return r
}

func checksum(hrp string, data []byte) []byte {
	values := append(hrpExpand(hrp), data...)
	values = append(values, 0, 0, 0, 0, 0, 0)
	mod := polymod(values) ^ bech32mConst
	r := make([]byte, 6)
	for i := range 6 {
		r[i] = byte(mod>>(5*(5-i))) & 31
	}
	return r
}

func convertBits(data []byte, from, to uint, pad bool) []byte {
	var acc, bits uint
	var r []byte
	maxv := uint(1)<<to - 1
	for _, v := range data {
		acc = acc<<from | uint(v)
		bits += from
		for bits >= to {
			bits -= to
			r = append(r, byte(acc>>bits&maxv))
		}
	}
	if pad && bits > 0 {
		r = append(r, byte(acc<<(to-bits)&maxv))
	}
	return r
}

// fromFiveBits converts 5-bit groups to bytes, rejecting nonzero padding.
func fromFiveBits(data []byte) ([]byte, bool) {
	var acc, bits uint
	var r []byte
	for _, v := range data {
		acc = acc<<5 | uint(v)
		bits += 5
		for bits >= 8 {
			bits -= 8
			r = append(r, byte(acc>>bits))
		}
	}
	if bits >= 5 || acc&(1<<bits-1) != 0 {
		return nil, false
	}
	return r, true
}
