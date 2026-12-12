package offer

import (
	"bytes"
	"compress/zlib"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/puzzles"
)

// Prefix is the bech32m prefix of an encoded offer.
const Prefix = "offer"

// CompressionVersion is the version Encode compresses with, the latest:
// chia writes no older one.
const CompressionVersion = 6

// maxDecompressed is the most a compressed offer may expand to, chia's
// limit.
const maxDecompressed = 6 * 1024 * 1024

//go:embed zdict/*.hex
var zdictFiles embed.FS

func legacy(name string) []byte {
	h, err := zdictFiles.ReadFile("zdict/" + name + ".clsp.hex")
	if err != nil {
		panic(err)
	}
	b, err := hex.DecodeString(strings.TrimSpace(string(h)))
	if err != nil {
		panic(err)
	}
	return b
}

// zdicts are the pieces of the compression dictionary, which version n
// concatenates the first n of (chia/wallet/util/puzzle_compression.py).
// The puzzles are those deployed when each version came out, so the two
// since replaced are kept here: the first CAT and the first settlement
// puzzle.
var zdicts = [][]byte{
	concat(puzzles.Standard, legacy("cat_v1")),
	legacy("settlement_payments_v1"),
	concat(puzzles.Singleton, puzzles.NFTStateLayer, puzzles.NFTOwnershipLayer, puzzles.NFTMetadataUpdater, puzzles.NFTRoyaltyTransferProgram),
	puzzles.CAT,
	puzzles.SettlementPayments,
	nil, // breaks compatibility with older versions on purpose
}

func concat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// zdict is the dictionary of a compression version.
func zdict(version int) []byte { return concat(zdicts[:version]...) }

// Compress is data compressed as chia compresses offers: the version, two
// bytes, then zlib with the version's dictionary. The output decompresses
// with chia's code but need not match its bytes, which depend on the zlib
// implementation.
func Compress(data []byte) []byte {
	var b bytes.Buffer
	b.Write([]byte{0, CompressionVersion})
	w, err := zlib.NewWriterLevelDict(&b, zlib.DefaultCompression, zdict(CompressionVersion))
	if err != nil {
		panic(err)
	}
	w.Write(data)
	w.Close()
	return b.Bytes()
}

// Decompress reverses Compress, for any version.
func Decompress(data []byte) ([]byte, error) {
	if len(data) < 2 {
		return nil, errors.New("offer: compressed data too short")
	}
	version := int(binary.BigEndian.Uint16(data))
	if version > len(zdicts) {
		return nil, fmt.Errorf("offer: compression version %d is newer than this code knows", version)
	}
	r, err := zlib.NewReaderDict(bytes.NewReader(data[2:]), zdict(version))
	if err != nil {
		return nil, fmt.Errorf("offer: %w", err)
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, maxDecompressed+1))
	if err != nil {
		return nil, fmt.Errorf("offer: %w", err)
	}
	if len(out) > maxDecompressed {
		return nil, errors.New("offer: decompresses to more than 6 MiB")
	}
	return out, nil
}

// Encode is the offer as text, offer1...: its serialized form,
// compressed, in bech32m.
func (o Offer) Encode() string { return address.EncodeBytes(Prefix, Compress(o.Bytes())) }

// Decode reads an offer from text. Like chia, it accepts any prefix and
// an uncompressed serialized form.
func Decode(s string) (Offer, error) {
	_, data, err := address.DecodeBytes(s)
	if err != nil {
		return Offer{}, fmt.Errorf("offer: %w", err)
	}
	b, derr := Decompress(data)
	if derr == nil {
		return FromBytes(b)
	}
	o, err := FromBytes(data)
	if err != nil && len(data) >= 2 && data[0] == 0 && data[1] >= 1 {
		return Offer{}, derr
	}
	return o, err
}
