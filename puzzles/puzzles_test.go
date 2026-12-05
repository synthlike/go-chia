package puzzles

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/chia"
)

// TestHashes checks each puzzle and its hash constant against the hashes
// chia_puzzles publishes (testdata/hashes.json, from tools/gen_vectors.py).
func TestHashes(t *testing.T) {
	b, err := os.ReadFile("testdata/hashes.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]chia.Bytes32
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		p chia.Program
		h chia.Bytes32
	}{
		"P2_DELEGATED_PUZZLE_OR_HIDDEN_PUZZLE": {Standard, StandardHash},
		"CAT_PUZZLE":                           {CAT, CATHash},
		"EVERYTHING_WITH_SIGNATURE":            {EverythingWithSignature, EverythingWithSignatureHash},
		"EVERYTHING_WITH_SINGLETON":            {EverythingWithSingleton, EverythingWithSingletonHash},
		"GENESIS_BY_COIN_ID":                   {GenesisByCoinID, GenesisByCoinIDHash},
		"DELEGATED_TAIL":                       {DelegatedTail, DelegatedTailHash},
		"SINGLETON_TOP_LAYER_V1_1":             {Singleton, SingletonHash},
		"SINGLETON_LAUNCHER":                   {SingletonLauncher, SingletonLauncherHash},
		"P2_SINGLETON":                         {P2Singleton, P2SingletonHash},
		"SETTLEMENT_PAYMENT":                   {SettlementPayments, SettlementPaymentsHash},
		"NFT_STATE_LAYER":                      {NFTStateLayer, NFTStateLayerHash},
		"NFT_OWNERSHIP_LAYER":                  {NFTOwnershipLayer, NFTOwnershipLayerHash},
		"NFT_OWNERSHIP_TRANSFER_PROGRAM_ONE_WAY_CLAIM_WITH_ROYALTIES": {NFTRoyaltyTransferProgram, NFTRoyaltyTransferProgramHash},
		"NFT_METADATA_UPDATER_DEFAULT":                                {NFTMetadataUpdater, NFTMetadataUpdaterHash},
		"DID_INNERPUZ":                                                {DIDInnerPuzzle, DIDInnerPuzzleHash},
		"P2_1_OF_N":                                                   {P2OneOfN, P2OneOfNHash},
		"AUGMENTED_CONDITION":                                         {AugmentedCondition, AugmentedConditionHash},
	}
	if len(cases) != len(want) {
		t.Errorf("%d puzzles, %d hashes", len(cases), len(want))
	}
	for name, c := range cases {
		if c.h != want[name] {
			t.Errorf("%s: constant %s, chia_puzzles has %s", name, c.h, want[name])
		}
		if got := c.p.TreeHash(); got != want[name] {
			t.Errorf("%s: puzzle hashes to %s, want %s", name, got, want[name])
		}
	}
	if DefaultHiddenPuzzle.TreeHash() != DefaultHiddenPuzzleHash {
		t.Error("DefaultHiddenPuzzleHash is wrong")
	}
}
