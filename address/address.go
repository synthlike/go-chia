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
func Encode(ph chia.Bytes32, prefix string) string {
	data := convertBits(ph[:], 8, 5, true)
	values := append(data, checksum(prefix, data)...)
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteByte('1')
	for _, v := range values {
		b.WriteByte(charset[v])
	}
	return b.String()
}

// Decode reads an address, returning its prefix and puzzle hash.
func Decode(addr string) (prefix string, ph chia.Bytes32, err error) {
	if strings.ToLower(addr) != addr && strings.ToUpper(addr) != addr {
		return "", ph, errors.New("address: mixed case")
	}
	addr = strings.ToLower(addr)
	sep := strings.LastIndexByte(addr, '1')
	if sep < 1 || sep+7 > len(addr) {
		return "", ph, errors.New("address: no separator or checksum")
	}
	prefix = addr[:sep]
	var values []byte
	for _, c := range addr[sep+1:] {
		i := strings.IndexRune(charset, c)
		if i < 0 {
			return "", ph, fmt.Errorf("address: bad character %q", c)
		}
		values = append(values, byte(i))
	}
	if polymod(append(hrpExpand(prefix), values...)) != bech32mConst {
		return "", ph, errors.New("address: bad checksum")
	}
	data := values[:len(values)-6]
	b, ok := fromFiveBits(data)
	if !ok || len(b) != 32 {
		return "", ph, errors.New("address: does not hold a 32-byte puzzle hash")
	}
	copy(ph[:], b)
	return prefix, ph, nil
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
