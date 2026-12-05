package standard

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/sign"
)

// testdata/vectors.json comes from chia-blockchain's wallet code, through
// tools/gen_vectors.py; its bundle passed chia_rs's mempool validation.
type vectors struct {
	Keys []struct {
		SK, PK         string
		SyntheticPK    string       `json:"synthetic_pk"`
		SyntheticSK    string       `json:"synthetic_sk"`
		Puzzle         chia.Program `json:"puzzle"`
		PuzzleHash     chia.Bytes32 `json:"puzzle_hash"`
		Address        string       `json:"address"`
		TestnetAddress string       `json:"testnet_address"`
	}
	Coins  []chia.Coin `json:"coins"`
	Bundle string      `json:"bundle"`
}

func load(t *testing.T) vectors {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func secretKey(t *testing.T, s string) bls.SecretKey {
	b, _ := hex.DecodeString(s)
	sk, err := bls.SecretKeyFromBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	return sk
}

func TestKeysAndPuzzles(t *testing.T) {
	for i, k := range load(t).Keys {
		sk := secretKey(t, k.SK)
		pk := sk.PublicKey()
		if got := SyntheticPublicKey(pk).String(); got != k.SyntheticPK {
			t.Errorf("key %d: synthetic public key %s, want %s", i, got, k.SyntheticPK)
		}
		synth := SyntheticSecretKey(sk)
		if b := synth.Bytes(); hex.EncodeToString(b[:]) != k.SyntheticSK {
			t.Errorf("key %d: synthetic secret key differs", i)
		}
		if !synth.PublicKey().Equal(SyntheticPublicKey(pk)) {
			t.Errorf("key %d: synthetic keys do not match", i)
		}
		l := New(pk)
		if !l.Puzzle().Equal(k.Puzzle) {
			t.Errorf("key %d: puzzle differs", i)
		}
		if l.PuzzleHash() != k.PuzzleHash || l.Puzzle().TreeHash() != k.PuzzleHash {
			t.Errorf("key %d: puzzle hash %s, want %s", i, l.PuzzleHash(), k.PuzzleHash)
		}
		if l.Address("xch") != k.Address || l.Address("txch") != k.TestnetAddress {
			t.Errorf("key %d: address %s, want %s", i, l.Address("xch"), k.Address)
		}
	}
}

// TestSend builds and signs the bundle the vectors hold: two coins paying
// 1200 mojos to the second key, with a fee of 100 and change.
func TestSend(t *testing.T) {
	v := load(t)
	sk := secretKey(t, v.Keys[0].SK)
	l := New(sk.PublicKey())
	spends, err := l.Send(v.Coins, []Payment{Hinted(v.Keys[1].PuzzleHash, 1200)}, 100, l.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sb, err := sign.SpendBundle(ctx, spends, network.Mainnet, sign.NewKeySigner(SyntheticSecretKey(sk)))
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(sb.Bytes()); got != v.Bundle {
		t.Errorf("bundle differs from chia-blockchain's\n got %s\nwant %s", got, v.Bundle)
	}
	adds, err := sb.Additions()
	if err != nil || len(adds) != 2 || adds[0].Amount != 1200 || adds[1].Amount != 200 {
		t.Errorf("additions %+v, %v", adds, err)
	}

	// on testnet the same spends need different signatures
	if err := sign.Verify(sb, network.Testnet11); !errors.Is(err, sign.ErrBadSignature) {
		t.Errorf("mainnet bundle verified on testnet11: %v", err)
	}
	// signing with the wallet key instead of the synthetic key fails
	_, err = sign.SpendBundle(ctx, spends, network.Mainnet, sign.NewKeySigner(sk))
	var missing *sign.MissingKeyError
	if !errors.As(err, &missing) {
		t.Errorf("signing with the wallet key: %v", err)
	}
	if _, err := l.Send(v.Coins, []Payment{{PuzzleHash: v.Keys[1].PuzzleHash, Amount: 1500}}, 1, l.PuzzleHash()); err == nil {
		t.Error("overspending accepted")
	}
	// a CREATE_COIN among the extra conditions comes out of the change
	spends, err = l.Send(v.Coins, nil, 100, l.PuzzleHash(), conditions.CreateCoin(v.Keys[1].PuzzleHash, 7))
	if err != nil {
		t.Fatal(err)
	}
	adds, err = chia.SpendBundle{CoinSpends: spends}.Additions()
	if err != nil || len(adds) != 2 || adds[0].Amount != 1500-100-7 || adds[1].Amount != 7 {
		t.Errorf("additions with an extra CREATE_COIN %+v, %v", adds, err)
	}
	other := New(secretKey(t, v.Keys[1].SK).PublicKey())
	if _, err := other.Send(v.Coins, nil, 0, l.PuzzleHash()); err == nil {
		t.Error("spending another key's coins accepted")
	}
}
