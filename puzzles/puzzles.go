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

	// EverythingWithSingleton is the TAIL that allows any issuance or
	// melt a singleton approves with a message (CHIP-0040).
	EverythingWithSingleton     = load("everything_with_singleton")
	EverythingWithSingletonHash = chia.MustBytes32("0876da2005fe6262d4504c27a1b6379227aba8adbbad3758cb0e329a4e74c6cc")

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

	// NFTStateLayer holds an NFT's metadata and the hash of the puzzle
	// that may update it.
	NFTStateLayer     = load("nft_state_layer")
	NFTStateLayerHash = chia.MustBytes32("a04d9f57764f54a43e4030befb4d80026e870519aaa66334aef8304f5d0393c2")

	// NFTOwnershipLayer holds an NFT's owner (a DID, or none) and the
	// transfer program that runs when the owner changes.
	NFTOwnershipLayer     = load("nft_ownership_layer")
	NFTOwnershipLayerHash = chia.MustBytes32("c5abea79afaa001b5427dfa0c8cf42ca6f38f5841b78f9b3c252733eb2de2726")

	// NFTRoyaltyTransferProgram is the standard transfer program: it
	// requires a royalty for every trade price an NFT is sold at.
	NFTRoyaltyTransferProgram     = load("nft_ownership_transfer_program_one_way_claim_with_royalties")
	NFTRoyaltyTransferProgramHash = chia.MustBytes32("025dee0fb1e9fa110302a7e9bfb6e381ca09618e2778b0184fa5c6b275cfce1f")

	// NFTMetadataUpdater is the default metadata updater: it adds URIs.
	NFTMetadataUpdater     = load("nft_metadata_updater_default")
	NFTMetadataUpdaterHash = chia.MustBytes32("fe8a4b4e27a2e29a4d3fc7ce9d527adbcaccbab6ada3903ccf3ba9a769d2d78b")

	// DIDInnerPuzzle is the DID1 inner puzzle: it holds the owner's p2
	// puzzle, the recovery list and the metadata.
	DIDInnerPuzzle     = load("did_innerpuz")
	DIDInnerPuzzleHash = chia.MustBytes32("33143d2bef64f14036742673afd158126b94284b4530a28c354fac202b0c910e")

	// P2OneOfN runs one of the puzzles in a merkle tree, with a proof that
	// its hash is a leaf.
	P2OneOfN     = load("p2_1_of_n")
	P2OneOfNHash = chia.MustBytes32("46b29fd87fbeb6737600c4543931222a6c1ed3db6fa5601a3ca284a9f4efe780")

	// AugmentedCondition prepends a condition to its inner puzzle's output.
	AugmentedCondition     = load("augmented_condition")
	AugmentedConditionHash = chia.MustBytes32("d303eafa617bedf0bc05850dd014e10fbddf622187dc07891a2aacba9d8a93f6")
)
