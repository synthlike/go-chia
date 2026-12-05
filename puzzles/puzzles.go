// Package puzzles has the compiled Chialisp puzzles go-chia spends, from
// chia_puzzles, with their tree hashes.
package puzzles

import (
	"embed"
	"strings"

	"github.com/synthlike/go-chia/chia"
)

//go:embed hex/*.clsp.hex
var files embed.FS

func load(name string) chia.Program {
	b, err := files.ReadFile("hex/" + name + ".clsp.hex")
	if err != nil {
		panic(err)
	}
	return chia.MustProgram(strings.TrimSpace(string(b)))
}

var (
	// Standard is the standard wallet puzzle,
	// p2_delegated_puzzle_or_hidden_puzzle, curried with a synthetic key.
	Standard     = load("p2_delegated_puzzle_or_hidden_puzzle")
	StandardHash = chia.MustBytes32("e9aaa49f45bad5c889b86ee3341550c155cfdd10c3a6757de618d20612fffd52")

	// DefaultHiddenPuzzle is (=), the hidden puzzle wallets use, which
	// fails for any solution.
	DefaultHiddenPuzzle     = chia.MustProgram("ff0980")
	DefaultHiddenPuzzleHash = chia.MustBytes32("711d6c4e32c92e53179b199484cf8c897542bc57f2b22582799f9d657eec4699")

	// CAT is the CAT2 outer puzzle.
	CAT     = load("cat_v2")
	CATHash = chia.MustBytes32("37bef360ee858133b69d595a906dc45d01af50379dad515eb9518abb7c1d2a7a")

	// EverythingWithSignature is the TAIL that allows any issuance or
	// melt signed by one key.
	EverythingWithSignature     = load("everything_with_signature")
	EverythingWithSignatureHash = chia.MustBytes32("1720d13250a7c16988eaf530331cefa9dd57a76b2c82236bec8bbbff91499b89")

	// GenesisByCoinID is the TAIL that allows a single issuance, from one
	// coin.
	GenesisByCoinID     = load("genesis_by_coin_id")
	GenesisByCoinIDHash = chia.MustBytes32("493afb89eed93ab86741b2aa61b8f5de495d33ff9b781dfc8919e602b2afa150")

	// DelegatedTail is the TAIL that runs any TAIL its key signs.
	DelegatedTail     = load("delegated_tail")
	DelegatedTailHash = chia.MustBytes32("999c3696e167f8a79d938adc11feba3a3dcb39ccff69a426d570706e7b8ec399")

	// Singleton is the singleton top layer, version 1.1.
	Singleton     = load("singleton_top_layer_v1_1")
	SingletonHash = chia.MustBytes32("7faa3253bfddd1e0decb0906b2dc6247bbc4cf608f58345d173adb63e8b47c9f")

	// SingletonLauncher is the puzzle of the coin a singleton is launched
	// from.
	SingletonLauncher     = load("singleton_launcher")
	SingletonLauncherHash = chia.MustBytes32("eff07522495060c066f66f32acc2a77e3a3e737aca8baea4d1a64ea4cdc13da9")

	// P2Singleton locks coins to a singleton: only its spends can claim
	// them.
	P2Singleton     = load("p2_singleton")
	P2SingletonHash = chia.MustBytes32("40f828d8dd55603f4ff9fbf6b73271e904e69406982f4fbefae2c8dcceaf9834")

	// SettlementPayments is the puzzle offers pay through.
	SettlementPayments     = load("settlement_payments")
	SettlementPaymentsHash = chia.MustBytes32("cfbfdeed5c4ca2de3d0bf520b9cb4bb7743a359bd2e6a188d19ce7dffc21d3e7")
)
