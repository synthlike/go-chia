package wallet

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

func master(t *testing.T) bls.SecretKey {
	t.Helper()
	m, err := keys.MasterFromMnemonic("hungry subway charge exit turkey maid deny message bounce worry sustain wrist")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestKeys(t *testing.T) {
	m := master(t)
	k, w := FromMaster(m), WatchOnly(m.PublicKey())
	k.Derive(5)
	if k.Count() != 5 || w.Count() != 0 {
		t.Fatalf("counts %d %d", k.Count(), w.Count())
	}
	for i := uint32(0); i < 5; i++ {
		pk := keys.WalletUnhardened(m, i).PublicKey()
		key := k.Key(i)
		if !key.PublicKey.Equal(pk) || key.PuzzleHash != standard.New(pk).PuzzleHash() || key.Hardened || key.Index != i {
			t.Fatalf("key %d = %+v", i, key)
		}
		if wk := w.Key(i); wk != key {
			t.Errorf("watch-only key %d differs", i)
		}
		h, ok := k.Hardened(i)
		if !ok || !h.PublicKey.Equal(keys.Wallet(m, i).PublicKey()) || !h.Hardened {
			t.Fatalf("hardened key %d = %+v", i, h)
		}
		if got, ok := k.Lookup(h.PuzzleHash); !ok || got != h {
			t.Errorf("Lookup(hardened %d) = %+v", i, got)
		}
		if w.Owns(h.PuzzleHash) {
			t.Errorf("watch-only wallet owns hardened %d", i)
		}
		synth := standard.SyntheticPublicKey(pk)
		if !k.HasKey(pk) || !k.HasKey(synth) || !w.HasKey(synth) {
			t.Errorf("HasKey misses key %d", i)
		}
	}
	if _, ok := w.Hardened(0); ok || w.CanSign() {
		t.Error("watch-only wallet has hardened keys")
	}
	// Key derives on demand
	if k.Key(9).Index != 9 || k.Count() != 10 {
		t.Errorf("Key(9) left %d keys", k.Count())
	}

	// it signs a send from index 3 and a hardened index 1, and nothing
	// else
	s := sim.New()
	a, b := s.Mint(k.Key(3).PuzzleHash, 1000), s.Mint(must(k.Hardened(1)).PuzzleHash, 500)
	s.Farm()
	spends := []chia.CoinSpend{
		k.Key(3).Layer().Spend(a, conditions.CreateCoin(k.Key(0).PuzzleHash, 1000)),
		must(k.Hardened(1)).Layer().Spend(b, conditions.CreateCoin(k.Key(0).PuzzleHash, 500)),
	}
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), k)
	if err != nil {
		t.Fatal(err)
	}
	if status, err := s.PushTx(sb); err != nil || status != rpc.StatusSuccess {
		t.Fatalf("push: %s, %v", status, err)
	}
	var missing *sign.MissingKeyError
	if _, err := sign.SpendBundle(context.Background(), spends, s.Network(), w); !errors.As(err, &missing) {
		t.Errorf("watch-only wallet signed: %v", err)
	}
	stranger := standard.New(bls.SecretKeyFromInt(bigOne()).PublicKey())
	c := s.Mint(stranger.PuzzleHash(), 1)
	if _, err := sign.SpendBundle(context.Background(), []chia.CoinSpend{stranger.Spend(c)}, s.Network(), k); !errors.As(err, &missing) {
		t.Errorf("signed for a stranger's key: %v", err)
	}
}

func must(k Key, ok bool) Key {
	if !ok {
		panic("no key")
	}
	return k
}

func TestDiscover(t *testing.T) {
	m := master(t)
	s := sim.New()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	node := rpc.New(srv.URL)
	ctx := context.Background()

	k := FromMaster(m)
	k.Derive(13)
	// a coin at unhardened 0, spent; one at hardened 4; and a coin
	// elsewhere hinted with unhardened 12, as a CAT or NFT sent to it is
	coin := s.Mint(k.Key(0).PuzzleHash, 1000)
	s.Mint(must(k.Hardened(4)).PuzzleHash, 1)
	s.Farm()
	hint := k.Key(12).PuzzleHash
	sb, err := sign.SpendBundle(ctx, []chia.CoinSpend{k.Key(0).Layer().Spend(coin,
		conditions.CreateCoin(chia.Bytes32{1}, 1000, hint[:]))}, s.Network(), k)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PushTx(sb); err != nil {
		t.Fatal(err)
	}
	s.Farm()

	for _, tc := range []struct {
		name string
		k    *Keys
		gap  uint32
		want uint32
	}{
		{"gap 10 reaches the hint", FromMaster(m), 10, 13},
		{"gap 5 stops after hardened 4", FromMaster(m), 5, 5},
		{"watch-only sees no hardened keys", WatchOnly(m.PublicKey()), 10, 1},
	} {
		got, err := Discover(ctx, node, tc.k, tc.gap)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want || tc.k.Count() < got+tc.gap {
			t.Errorf("%s: %d in use, %d derived; want %d", tc.name, got, tc.k.Count(), tc.want)
		}
	}
	if got, err := Discover(ctx, node, FromMaster(bls.SecretKeyFromInt(bigOne())), 3); err != nil || got != 0 {
		t.Errorf("an unused wallet: %d, %v", got, err)
	}
}
