// Package sign works out which signatures a set of coin spends needs and
// signs them into a spend bundle.
//
// Signing goes through the Signer interface, so keys can stay in a key
// management service or another process; KeySigner holds keys in memory.
package sign

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
)

// Required is one signature a spend needs: PublicKey's signature (in the
// AugSchemeMPL scheme, which prepends the key) of Message.
type Required struct {
	PublicKey bls.PublicKey
	// Message is the full message to sign: the condition's message and,
	// for every kind but AGG_SIG_UNSAFE, the coin data its opcode names
	// and the network's additional data.
	Message []byte
	// Opcode and Coin say where the requirement comes from.
	Opcode conditions.Opcode
	Coin   chia.Coin
	// RawMessage is the message in the condition.
	RawMessage []byte
}

// RequiredSignatures checks each spend's puzzle hash, runs its puzzle, and
// lists the signatures its AGG_SIG_* conditions require on network net.
func RequiredSignatures(spends []chia.CoinSpend, net network.Network) ([]Required, error) {
	var reqs []Required
	for _, cs := range spends {
		if cs.PuzzleReveal.TreeHash() != cs.Coin.PuzzleHash {
			return nil, fmt.Errorf("sign: coin %s: puzzle reveal does not match puzzle hash", cs.Coin.ID())
		}
		out, _, err := cs.PuzzleReveal.Run(cs.Solution, chia.MaxBlockCost)
		if err != nil {
			return nil, fmt.Errorf("sign: running the puzzle of coin %s: %w", cs.Coin.ID(), err)
		}
		conds, err := conditions.Parse(out)
		if err != nil {
			return nil, fmt.Errorf("sign: coin %s: %w", cs.Coin.ID(), err)
		}
		for _, c := range conds {
			if !c.Opcode.IsAggSig() {
				continue
			}
			pk, msg, ok := c.AsAggSig()
			if !ok {
				return nil, fmt.Errorf("sign: coin %s has a malformed %s: %s", cs.Coin.ID(), c.Opcode, c)
			}
			reqs = append(reqs, Required{
				PublicKey:  pk,
				Message:    FinalMessage(c.Opcode, msg, cs.Coin, net),
				Opcode:     c.Opcode,
				Coin:       cs.Coin,
				RawMessage: msg,
			})
		}
	}
	return reqs, nil
}

// FinalMessage is what an AGG_SIG_* condition with opcode op and message
// msg in coin's spend requires a signature of.
func FinalMessage(op conditions.Opcode, msg []byte, coin chia.Coin, net network.Network) []byte {
	if op == conditions.AggSigUnsafeOp {
		return bytes.Clone(msg)
	}
	r := bytes.Clone(msg)
	switch op {
	case conditions.AggSigMeOp:
		id := coin.ID()
		r = append(r, id[:]...)
	case conditions.AggSigParentOp:
		r = append(r, coin.ParentCoinInfo[:]...)
	case conditions.AggSigPuzzleOp:
		r = append(r, coin.PuzzleHash[:]...)
	case conditions.AggSigAmountOp:
		r = append(r, chia.AmountBytes(coin.Amount)...)
	case conditions.AggSigPuzzleAmountOp:
		r = append(append(r, coin.PuzzleHash[:]...), chia.AmountBytes(coin.Amount)...)
	case conditions.AggSigParentAmountOp:
		r = append(append(r, coin.ParentCoinInfo[:]...), chia.AmountBytes(coin.Amount)...)
	case conditions.AggSigParentPuzzleOp:
		r = append(append(r, coin.ParentCoinInfo[:]...), coin.PuzzleHash[:]...)
	}
	return append(r, net.AggSigAdditionalData(op)...)
}

// Signer signs required signatures, returning one signature for each.
type Signer interface {
	Sign(ctx context.Context, reqs []Required) ([]bls.Signature, error)
}

// KeySigner is a Signer that holds secret keys in memory. For standard
// puzzle spends it needs the synthetic secret keys (see
// standard.SyntheticSecretKey), not the wallet keys themselves.
type KeySigner struct {
	keys map[[48]byte]bls.SecretKey
}

// NewKeySigner is a KeySigner with keys.
func NewKeySigner(keys ...bls.SecretKey) *KeySigner {
	s := &KeySigner{keys: map[[48]byte]bls.SecretKey{}}
	for _, k := range keys {
		s.Add(k)
	}
	return s
}

// Add adds a key.
func (s *KeySigner) Add(sk bls.SecretKey) {
	if s.keys == nil {
		s.keys = map[[48]byte]bls.SecretKey{}
	}
	s.keys[sk.PublicKey().Bytes()] = sk
}

// MissingKeyError is the error of a Signer that does not have a key.
type MissingKeyError struct{ PublicKey bls.PublicKey }

func (e *MissingKeyError) Error() string {
	return "sign: no secret key for public key " + e.PublicKey.String()
}

// Sign signs each requirement with the key for its public key.
func (s *KeySigner) Sign(ctx context.Context, reqs []Required) ([]bls.Signature, error) {
	sigs := make([]bls.Signature, len(reqs))
	for i, r := range reqs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sk, ok := s.keys[r.PublicKey.Bytes()]
		if !ok {
			return nil, &MissingKeyError{r.PublicKey}
		}
		sigs[i] = bls.Sign(sk, r.Message)
	}
	return sigs, nil
}

// SpendBundle signs spends with signer for network net, returning the
// spend bundle with the aggregated signature, after checking it.
func SpendBundle(ctx context.Context, spends []chia.CoinSpend, net network.Network, signer Signer) (chia.SpendBundle, error) {
	reqs, err := RequiredSignatures(spends, net)
	if err != nil {
		return chia.SpendBundle{}, err
	}
	sigs, err := signer.Sign(ctx, reqs)
	if err != nil {
		return chia.SpendBundle{}, err
	}
	if len(sigs) != len(reqs) {
		return chia.SpendBundle{}, fmt.Errorf("sign: signer gave %d signatures for %d requirements", len(sigs), len(reqs))
	}
	agg := bls.Aggregate(sigs...)
	if err := verifyRequirements(reqs, agg); err != nil {
		return chia.SpendBundle{}, err
	}
	return chia.SpendBundle{CoinSpends: slices.Clone(spends), AggregatedSignature: agg}, nil
}

// ErrBadSignature is Verify's error for a signature that does not match.
var ErrBadSignature = errors.New("sign: aggregated signature does not verify")

// Verify checks a spend bundle's aggregated signature against what its
// spends require on network net.
func Verify(sb chia.SpendBundle, net network.Network) error {
	reqs, err := RequiredSignatures(sb.CoinSpends, net)
	if err != nil {
		return err
	}
	return verifyRequirements(reqs, sb.AggregatedSignature)
}

func verifyRequirements(reqs []Required, sig bls.Signature) error {
	pks := make([]bls.PublicKey, len(reqs))
	msgs := make([][]byte, len(reqs))
	for i, r := range reqs {
		pks[i], msgs[i] = r.PublicKey, r.Message
	}
	if !bls.AggregateVerify(pks, msgs, sig) {
		return ErrBadSignature
	}
	return nil
}
