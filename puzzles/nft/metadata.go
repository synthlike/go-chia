package nft

import (
	"github.com/synthlike/go-chia/chia"
)

// Metadata is the usual content of an NFT's metadata: an association list
// of URIs, content hashes and edition numbers.
type Metadata struct {
	DataURIs []string
	DataHash []byte
	MetaURIs []string
	MetaHash []byte
	// LicenseURIs and LicenseHash say where the license is.
	LicenseURIs   []string
	LicenseHash   []byte
	EditionNumber uint64
	EditionTotal  uint64
}

func uris(us []string) chia.Program {
	items := make([]chia.Program, len(us))
	for i, u := range us {
		items[i] = chia.String(u)
	}
	return chia.List(items...)
}

// Program is the metadata as the state layer holds it, in the order the
// reference wallet's nft_mint_nft writes it: u, h, mu, lu, sn, st, then mh
// and lh if there are hashes for the metadata and license.
func (m Metadata) Program() chia.Program {
	kv := []chia.Program{
		chia.Cons(chia.String("u"), uris(m.DataURIs)),
		chia.Cons(chia.String("h"), chia.Atom(m.DataHash)),
		chia.Cons(chia.String("mu"), uris(m.MetaURIs)),
		chia.Cons(chia.String("lu"), uris(m.LicenseURIs)),
		chia.Cons(chia.String("sn"), chia.Uint(m.EditionNumber)),
		chia.Cons(chia.String("st"), chia.Uint(m.EditionTotal)),
	}
	if m.MetaHash != nil {
		kv = append(kv, chia.Cons(chia.String("mh"), chia.Atom(m.MetaHash)))
	}
	if m.LicenseHash != nil {
		kv = append(kv, chia.Cons(chia.String("lh"), chia.Atom(m.LicenseHash)))
	}
	return chia.List(kv...)
}

// ParseMetadata reads the keys Metadata knows from an NFT's metadata and
// ignores the rest.
func ParseMetadata(p chia.Program) (Metadata, bool) {
	items, ok := p.ListItems()
	if !ok {
		return Metadata{}, false
	}
	var m Metadata
	list := func(v chia.Program) []string {
		xs, ok := v.ListItems()
		if !ok {
			return nil
		}
		out := []string{}
		for _, x := range xs {
			if b, ok := x.AtomBytes(); ok {
				out = append(out, string(b))
			}
		}
		return out
	}
	for _, it := range items {
		k, v, ok := it.Pair()
		if !ok {
			return Metadata{}, false
		}
		key, _ := k.AtomBytes()
		b, isAtom := v.AtomBytes()
		switch string(key) {
		case "u":
			m.DataURIs = list(v)
		case "mu":
			m.MetaURIs = list(v)
		case "lu":
			m.LicenseURIs = list(v)
		case "h":
			m.DataHash = b
		case "mh":
			m.MetaHash = b
		case "lh":
			m.LicenseHash = b
		case "sn":
			if isAtom {
				m.EditionNumber, _ = v.AsUint64()
			}
		case "st":
			if isAtom {
				m.EditionTotal, _ = v.AsUint64()
			}
		}
	}
	return m, true
}
