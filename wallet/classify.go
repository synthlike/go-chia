package wallet

import (
	"fmt"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/clawback"
	"github.com/synthlike/go-chia/puzzles/did"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/singleton"
)

// Kind is what a coin holds.
type Kind int

const (
	// KindXCH is a coin that go-chia recognizes no wrapping in: its
	// puzzle, a standard puzzle or any other, owns its mojos directly.
	KindXCH Kind = iota
	KindCAT
	KindNFT
	KindDID
	// KindSingleton is a singleton that is neither an NFT nor a DID, or
	// an eve singleton, whose launcher reveals too little to tell.
	KindSingleton
)

func (k Kind) String() string {
	switch k {
	case KindXCH:
		return "XCH"
	case KindCAT:
		return "CAT"
	case KindNFT:
		return "NFT"
	case KindDID:
		return "DID"
	case KindSingleton:
		return "singleton"
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// CoinInfo is what a coin is and who owns it.
type CoinInfo struct {
	Coin chia.Coin
	Kind Kind
	// ID is a CAT's asset ID, or the launcher ID of an NFT, DID or other
	// singleton; zero for XCH.
	ID chia.Bytes32
	// Owner is the hash of the puzzle that controls the coin inside its
	// wrapping: an XCH coin's own puzzle hash, a CAT's inner puzzle hash,
	// an NFT's or DID's p2 puzzle hash, a singleton's inner puzzle hash.
	// For a wallet's coins it is one of its standard puzzle hashes
	// (Keys.Owns). It is zero for an eve singleton.
	Owner chia.Bytes32
	// Clawback is the clawback that locks the coin, an XCH coin or a CAT
	// whose Owner is its puzzle hash, when Classify could read it from
	// the creating spend's memos.
	Clawback *clawback.Clawback

	// The driver's view of the coin, by kind. Identify, which sees only
	// the coin's own spend, leaves their lineage proofs empty.
	CAT       *cat.Cat
	NFT       *nft.NFT
	DID       *did.DID
	Singleton *singleton.Singleton
}

// Asset is the coin's asset: KindXCH with a zero ID, a CAT's asset ID,
// or the launcher ID of an NFT, DID or other singleton.
func (c CoinInfo) Asset() Asset { return Asset{Kind: c.Kind, ID: c.ID} }

// Asset names an asset: XCH, a CAT, or one NFT, DID or other singleton.
type Asset struct {
	Kind Kind
	ID   chia.Bytes32
}

func (a Asset) String() string {
	if a.Kind == KindXCH {
		return "XCH"
	}
	return fmt.Sprintf("%s %s", a.Kind, a.ID)
}

// Classify tells what coin is from the spend of its parent, which created
// it, as a wallet or indexer finds coins: by puzzle hash or hint, then
// fetching the parent's spend. It reports an error if the parent's spend
// does not create the coin.
func Classify(parent chia.CoinSpend, coin chia.Coin) (CoinInfo, error) {
	if err := creates(parent, coin); err != nil {
		return CoinInfo{}, err
	}
	return classifyCreated(parent, coin), nil
}

func classifyCreated(parent chia.CoinSpend, coin chia.Coin) CoinInfo {
	info := CoinInfo{Coin: coin, Kind: KindXCH, Owner: coin.PuzzleHash}
	puzzle := parent.PuzzleReveal

	if parent.Coin.PuzzleHash == puzzles.SingletonLauncherHash {
		return CoinInfo{Coin: coin, Kind: KindSingleton, ID: parent.Coin.ID()}
	}
	if _, _, ok := cat.Parse(puzzle); ok {
		if c, err := cat.FromParentSpend(parent, coin); err == nil {
			info = CoinInfo{Coin: coin, Kind: KindCAT, ID: c.AssetID, Owner: c.InnerPuzzleHash, CAT: &c}
		}
	} else if _, _, ok := nft.Parse(puzzle); ok {
		if n, err := nft.FromParentSpend(parent, coin); err == nil {
			return CoinInfo{Coin: coin, Kind: KindNFT, ID: n.LauncherID, Owner: n.P2PuzzleHash, NFT: &n}
		}
	} else if _, _, ok := did.Parse(puzzle); ok {
		if d, err := did.FromParentSpend(parent, coin); err == nil {
			return CoinInfo{Coin: coin, Kind: KindDID, ID: d.LauncherID, Owner: d.P2PuzzleHash, DID: &d}
		}
	} else if _, _, ok := singleton.Parse(puzzle); ok {
		if s, err := singleton.Next(parent, chia.Bytes32{}); err == nil && s.Coin == coin {
			return CoinInfo{Coin: coin, Kind: KindSingleton, ID: s.LauncherID, Owner: s.InnerPuzzleHash, Singleton: &s}
		}
	}
	// an XCH coin or a CAT, perhaps locked by a clawback
	if c, err := clawback.FromParentSpend(parent, coin); err == nil {
		info.Clawback = &c
	}
	return info
}

// creates reports an error unless parent's spend creates coin.
func creates(parent chia.CoinSpend, coin chia.Coin) error {
	if coin.ParentCoinInfo != parent.Coin.ID() {
		return fmt.Errorf("wallet: coin %s is not a child of coin %s", coin.ID(), parent.Coin.ID())
	}
	if parent.PuzzleReveal.TreeHash() != parent.Coin.PuzzleHash {
		return fmt.Errorf("wallet: parent coin %s: puzzle reveal does not match puzzle hash", parent.Coin.ID())
	}
	out, _, err := parent.PuzzleReveal.Run(parent.Solution, chia.MaxBlockCost)
	if err != nil {
		return fmt.Errorf("wallet: running the parent's puzzle: %w", err)
	}
	conds, err := conditions.Parse(out)
	if err != nil {
		return err
	}
	for _, c := range conds {
		if cc, ok := c.AsCreateCoin(); ok && cc.PuzzleHash == coin.PuzzleHash && cc.Amount == coin.Amount {
			return nil
		}
	}
	return fmt.Errorf("wallet: the parent's spend does not create coin %s", coin.ID())
}

// Identify tells what the coin a spend spends is, from the spend alone:
// its puzzle reveals a CAT's asset ID and inner puzzle, an NFT's or DID's
// state, or a singleton's launcher ID. It cannot see a clawback, whose
// terms are in the creating spend's memos: a clawback's coin shows as
// owned by the clawback's puzzle hash.
func Identify(spend chia.CoinSpend) CoinInfo {
	coin, puzzle := spend.Coin, spend.PuzzleReveal
	if assetID, inner, ok := cat.Parse(puzzle); ok {
		c := cat.Cat{Coin: coin, AssetID: assetID, InnerPuzzleHash: inner.TreeHash()}
		return CoinInfo{Coin: coin, Kind: KindCAT, ID: assetID, Owner: c.InnerPuzzleHash, CAT: &c}
	}
	if n, _, ok := nft.Parse(puzzle); ok {
		n.Coin = coin
		return CoinInfo{Coin: coin, Kind: KindNFT, ID: n.LauncherID, Owner: n.P2PuzzleHash, NFT: &n}
	}
	if d, _, ok := did.Parse(puzzle); ok {
		d.Coin = coin
		return CoinInfo{Coin: coin, Kind: KindDID, ID: d.LauncherID, Owner: d.P2PuzzleHash, DID: &d}
	}
	if launcherID, inner, ok := singleton.Parse(puzzle); ok {
		s := singleton.Singleton{Coin: coin, LauncherID: launcherID, InnerPuzzleHash: inner.TreeHash()}
		return CoinInfo{Coin: coin, Kind: KindSingleton, ID: launcherID, Owner: s.InnerPuzzleHash, Singleton: &s}
	}
	return CoinInfo{Coin: coin, Kind: KindXCH, Owner: coin.PuzzleHash}
}
