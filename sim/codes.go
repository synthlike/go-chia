// Code generated from chia-blockchain's chia/util/errors.py; DO NOT EDIT.

package sim

// Error codes, with the numbers and names of chia-blockchain's Err enum.
const (
	DoesNotExtend                         Code = -1
	BadHeaderSignature                    Code = -2
	MissingFromStorage                    Code = -3
	InvalidProtocolMessage                Code = -4
	SelfConnection                        Code = -5
	InvalidHandshake                      Code = -6
	InvalidAck                            Code = -7
	IncompatibleProtocolVersion           Code = -8
	DuplicateConnection                   Code = -9
	BlockNotInBlockchain                  Code = -10
	NoProofOfSpaceFound                   Code = -11
	PeersDontHaveBlock                    Code = -12
	MaxInboundConnectionsReached          Code = -13
	Unknown                               Code = 1
	InvalidBlockSolution                  Code = 2
	InvalidCoinSolution                   Code = 3
	DuplicateOutput                       Code = 4
	DoubleSpend                           Code = 5
	UnknownUnspent                        Code = 6
	BadAggregateSignature                 Code = 7
	WrongPuzzleHash                       Code = 8
	BadFarmerCoinAmount                   Code = 9
	InvalidCondition                      Code = 10
	AssertMyCoinIdFailed                  Code = 11
	AssertAnnounceConsumedFailed          Code = 12
	AssertHeightRelativeFailed            Code = 13
	AssertHeightAbsoluteFailed            Code = 14
	AssertSecondsAbsoluteFailed           Code = 15
	CoinAmountExceedsMaximum              Code = 16
	SexpError                             Code = 17
	InvalidFeeLowFee                      Code = 18
	MempoolConflict                       Code = 19
	MintingCoin                           Code = 20
	ExtendsUnknownBlock                   Code = 21
	CoinbaseNotYetSpendable               Code = 22
	BlockCostExceedsMax                   Code = 23
	BadAdditionRoot                       Code = 24
	BadRemovalRoot                        Code = 25
	InvalidPospaceHash                    Code = 26
	InvalidCoinbaseSignature              Code = 27
	InvalidPlotSignature                  Code = 28
	TimestampTooFarInPast                 Code = 29
	TimestampTooFarInFuture               Code = 30
	InvalidTransactionsFilterHash         Code = 31
	InvalidPospaceChallenge               Code = 32
	InvalidPospace                        Code = 33
	InvalidHeight                         Code = 34
	InvalidCoinbaseAmount                 Code = 35
	InvalidMerkleRoot                     Code = 36
	InvalidBlockFeeAmount                 Code = 37
	InvalidWeight                         Code = 38
	InvalidTotalIters                     Code = 39
	BlockIsNotFinished                    Code = 40
	InvalidNumIterations                  Code = 41
	InvalidPot                            Code = 42
	InvalidPotChallenge                   Code = 43
	InvalidTransactionsGeneratorHash      Code = 44
	InvalidPoolTarget                     Code = 45
	InvalidCoinbaseParent                 Code = 46
	InvalidFeesCoinParent                 Code = 47
	ReserveFeeConditionFailed             Code = 48
	NotBlockButHasData                    Code = 49
	IsTransactionBlockButNoData           Code = 50
	InvalidPrevBlockHash                  Code = 51
	InvalidTransactionsInfoHash           Code = 52
	InvalidFoliageBlockHash               Code = 53
	InvalidRewardCoins                    Code = 54
	InvalidBlockCost                      Code = 55
	NoEndOfSlotInfo                       Code = 56
	InvalidPrevChallengeSlotHash          Code = 57
	InvalidSubEpochSummaryHash            Code = 58
	NoSubEpochSummaryHash                 Code = 59
	ShouldNotMakeChallengeBlock           Code = 60
	ShouldMakeChallengeBlock              Code = 61
	InvalidChallengeChainData             Code = 62
	InvalidCcEosVdf                       Code = 65
	InvalidRcEosVdf                       Code = 66
	InvalidChallengeSlotHashRc            Code = 67
	InvalidPriorPointRc                   Code = 68
	InvalidDeficit                        Code = 69
	InvalidSubEpochSummary                Code = 70
	InvalidPrevSubEpochSummaryHash        Code = 71
	InvalidRewardChainHash                Code = 72
	InvalidSubEpochOverflow               Code = 73
	InvalidNewDifficulty                  Code = 74
	InvalidNewSubSlotIters                Code = 75
	InvalidCcSpVdf                        Code = 76
	InvalidRcSpVdf                        Code = 77
	InvalidCcSignature                    Code = 78
	InvalidRcSignature                    Code = 79
	CannotMakeCcBlock                     Code = 80
	InvalidRcSpPrevIp                     Code = 81
	InvalidRcIpPrevIp                     Code = 82
	InvalidIsTransactionBlock             Code = 83
	InvalidUrsbHash                       Code = 84
	OldPoolTarget                         Code = 85
	InvalidPoolSignature                  Code = 86
	InvalidFoliageBlockPresence           Code = 87
	InvalidCcIpVdf                        Code = 88
	InvalidRcIpVdf                        Code = 89
	IpShouldBeNone                        Code = 90
	InvalidRewardBlockHash                Code = 91
	InvalidMadeNonOverflowInfusions       Code = 92
	NoOverflowsInFirstSubSlotNewEpoch     Code = 93
	MempoolNotInitialized                 Code = 94
	ShouldNotHaveIcc                      Code = 95
	ShouldHaveIcc                         Code = 96
	InvalidIccVdf                         Code = 97
	InvalidIccHashCc                      Code = 98
	InvalidIccHashRc                      Code = 99
	InvalidIccEosVdf                      Code = 100
	InvalidSpIndex                        Code = 101
	TooManyBlocks                         Code = 102
	InvalidCcChallenge                    Code = 103
	InvalidPrefarm                        Code = 104
	AssertSecondsRelativeFailed           Code = 105
	BadCoinbaseSignature                  Code = 106
	NoTransactionsWhileSyncing            Code = 108
	AlreadyIncludingTransaction           Code = 109
	IncompatibleNetworkId                 Code = 110
	PreSoftForkMaxGeneratorSize           Code = 111
	InvalidRequiredIters                  Code = 112
	TooManyGeneratorRefs                  Code = 113
	AssertMyParentIdFailed                Code = 114
	AssertMyPuzzlehashFailed              Code = 115
	AssertMyAmountFailed                  Code = 116
	GeneratorRuntimeError                 Code = 117
	InvalidCostResult                     Code = 118
	InvalidTransactionsGeneratorRefsRoot  Code = 119
	FutureGeneratorRefs                   Code = 120
	GeneratorRefHasNoGenerator            Code = 121
	DoubleSpendInFork                     Code = 122
	InvalidFeeTooCloseToZero              Code = 123
	CoinAmountNegative                    Code = 124
	InternalProtocolError                 Code = 125
	InvalidSpendBundle                    Code = 126
	FailedGettingGeneratorMultiprocessing Code = 127
	AssertBeforeSecondsAbsoluteFailed     Code = 128
	AssertBeforeSecondsRelativeFailed     Code = 129
	AssertBeforeHeightAbsoluteFailed      Code = 130
	AssertBeforeHeightRelativeFailed      Code = 131
	AssertConcurrentSpendFailed           Code = 132
	AssertConcurrentPuzzleFailed          Code = 133
	ImpossibleSecondsRelativeConstraints  Code = 134
	ImpossibleSecondsAbsoluteConstraints  Code = 135
	ImpossibleHeightRelativeConstraints   Code = 136
	ImpossibleHeightAbsoluteConstraints   Code = 137
	AssertMyBirthSecondsFailed            Code = 138
	AssertMyBirthHeightFailed             Code = 139
	AssertEphemeralFailed                 Code = 140
	EphemeralRelativeCondition            Code = 141
	InvalidSoftforkCondition              Code = 142
	InvalidSoftforkCost                   Code = 143
	TooManyAnnouncements                  Code = 144
	InvalidMessageMode                    Code = 145
	InvalidCoinId                         Code = 146
	MessageNotSentOrReceived              Code = 147
	InvalidTransactionsGeneratorEncoding  Code = 148
	TooManySpends                         Code = 149
	InvalidHeaderMmrRoot                  Code = 150
	InvalidBlockVersion                   Code = 151
	Timeout                               Code = 152
	ComplexGeneratorReceived              Code = 153
	AssumevalidBlockMismatch              Code = 154
)

var codeNames = map[Code]string{
	DoesNotExtend:                         "DOES_NOT_EXTEND",
	BadHeaderSignature:                    "BAD_HEADER_SIGNATURE",
	MissingFromStorage:                    "MISSING_FROM_STORAGE",
	InvalidProtocolMessage:                "INVALID_PROTOCOL_MESSAGE",
	SelfConnection:                        "SELF_CONNECTION",
	InvalidHandshake:                      "INVALID_HANDSHAKE",
	InvalidAck:                            "INVALID_ACK",
	IncompatibleProtocolVersion:           "INCOMPATIBLE_PROTOCOL_VERSION",
	DuplicateConnection:                   "DUPLICATE_CONNECTION",
	BlockNotInBlockchain:                  "BLOCK_NOT_IN_BLOCKCHAIN",
	NoProofOfSpaceFound:                   "NO_PROOF_OF_SPACE_FOUND",
	PeersDontHaveBlock:                    "PEERS_DONT_HAVE_BLOCK",
	MaxInboundConnectionsReached:          "MAX_INBOUND_CONNECTIONS_REACHED",
	Unknown:                               "UNKNOWN",
	InvalidBlockSolution:                  "INVALID_BLOCK_SOLUTION",
	InvalidCoinSolution:                   "INVALID_COIN_SOLUTION",
	DuplicateOutput:                       "DUPLICATE_OUTPUT",
	DoubleSpend:                           "DOUBLE_SPEND",
	UnknownUnspent:                        "UNKNOWN_UNSPENT",
	BadAggregateSignature:                 "BAD_AGGREGATE_SIGNATURE",
	WrongPuzzleHash:                       "WRONG_PUZZLE_HASH",
	BadFarmerCoinAmount:                   "BAD_FARMER_COIN_AMOUNT",
	InvalidCondition:                      "INVALID_CONDITION",
	AssertMyCoinIdFailed:                  "ASSERT_MY_COIN_ID_FAILED",
	AssertAnnounceConsumedFailed:          "ASSERT_ANNOUNCE_CONSUMED_FAILED",
	AssertHeightRelativeFailed:            "ASSERT_HEIGHT_RELATIVE_FAILED",
	AssertHeightAbsoluteFailed:            "ASSERT_HEIGHT_ABSOLUTE_FAILED",
	AssertSecondsAbsoluteFailed:           "ASSERT_SECONDS_ABSOLUTE_FAILED",
	CoinAmountExceedsMaximum:              "COIN_AMOUNT_EXCEEDS_MAXIMUM",
	SexpError:                             "SEXP_ERROR",
	InvalidFeeLowFee:                      "INVALID_FEE_LOW_FEE",
	MempoolConflict:                       "MEMPOOL_CONFLICT",
	MintingCoin:                           "MINTING_COIN",
	ExtendsUnknownBlock:                   "EXTENDS_UNKNOWN_BLOCK",
	CoinbaseNotYetSpendable:               "COINBASE_NOT_YET_SPENDABLE",
	BlockCostExceedsMax:                   "BLOCK_COST_EXCEEDS_MAX",
	BadAdditionRoot:                       "BAD_ADDITION_ROOT",
	BadRemovalRoot:                        "BAD_REMOVAL_ROOT",
	InvalidPospaceHash:                    "INVALID_POSPACE_HASH",
	InvalidCoinbaseSignature:              "INVALID_COINBASE_SIGNATURE",
	InvalidPlotSignature:                  "INVALID_PLOT_SIGNATURE",
	TimestampTooFarInPast:                 "TIMESTAMP_TOO_FAR_IN_PAST",
	TimestampTooFarInFuture:               "TIMESTAMP_TOO_FAR_IN_FUTURE",
	InvalidTransactionsFilterHash:         "INVALID_TRANSACTIONS_FILTER_HASH",
	InvalidPospaceChallenge:               "INVALID_POSPACE_CHALLENGE",
	InvalidPospace:                        "INVALID_POSPACE",
	InvalidHeight:                         "INVALID_HEIGHT",
	InvalidCoinbaseAmount:                 "INVALID_COINBASE_AMOUNT",
	InvalidMerkleRoot:                     "INVALID_MERKLE_ROOT",
	InvalidBlockFeeAmount:                 "INVALID_BLOCK_FEE_AMOUNT",
	InvalidWeight:                         "INVALID_WEIGHT",
	InvalidTotalIters:                     "INVALID_TOTAL_ITERS",
	BlockIsNotFinished:                    "BLOCK_IS_NOT_FINISHED",
	InvalidNumIterations:                  "INVALID_NUM_ITERATIONS",
	InvalidPot:                            "INVALID_POT",
	InvalidPotChallenge:                   "INVALID_POT_CHALLENGE",
	InvalidTransactionsGeneratorHash:      "INVALID_TRANSACTIONS_GENERATOR_HASH",
	InvalidPoolTarget:                     "INVALID_POOL_TARGET",
	InvalidCoinbaseParent:                 "INVALID_COINBASE_PARENT",
	InvalidFeesCoinParent:                 "INVALID_FEES_COIN_PARENT",
	ReserveFeeConditionFailed:             "RESERVE_FEE_CONDITION_FAILED",
	NotBlockButHasData:                    "NOT_BLOCK_BUT_HAS_DATA",
	IsTransactionBlockButNoData:           "IS_TRANSACTION_BLOCK_BUT_NO_DATA",
	InvalidPrevBlockHash:                  "INVALID_PREV_BLOCK_HASH",
	InvalidTransactionsInfoHash:           "INVALID_TRANSACTIONS_INFO_HASH",
	InvalidFoliageBlockHash:               "INVALID_FOLIAGE_BLOCK_HASH",
	InvalidRewardCoins:                    "INVALID_REWARD_COINS",
	InvalidBlockCost:                      "INVALID_BLOCK_COST",
	NoEndOfSlotInfo:                       "NO_END_OF_SLOT_INFO",
	InvalidPrevChallengeSlotHash:          "INVALID_PREV_CHALLENGE_SLOT_HASH",
	InvalidSubEpochSummaryHash:            "INVALID_SUB_EPOCH_SUMMARY_HASH",
	NoSubEpochSummaryHash:                 "NO_SUB_EPOCH_SUMMARY_HASH",
	ShouldNotMakeChallengeBlock:           "SHOULD_NOT_MAKE_CHALLENGE_BLOCK",
	ShouldMakeChallengeBlock:              "SHOULD_MAKE_CHALLENGE_BLOCK",
	InvalidChallengeChainData:             "INVALID_CHALLENGE_CHAIN_DATA",
	InvalidCcEosVdf:                       "INVALID_CC_EOS_VDF",
	InvalidRcEosVdf:                       "INVALID_RC_EOS_VDF",
	InvalidChallengeSlotHashRc:            "INVALID_CHALLENGE_SLOT_HASH_RC",
	InvalidPriorPointRc:                   "INVALID_PRIOR_POINT_RC",
	InvalidDeficit:                        "INVALID_DEFICIT",
	InvalidSubEpochSummary:                "INVALID_SUB_EPOCH_SUMMARY",
	InvalidPrevSubEpochSummaryHash:        "INVALID_PREV_SUB_EPOCH_SUMMARY_HASH",
	InvalidRewardChainHash:                "INVALID_REWARD_CHAIN_HASH",
	InvalidSubEpochOverflow:               "INVALID_SUB_EPOCH_OVERFLOW",
	InvalidNewDifficulty:                  "INVALID_NEW_DIFFICULTY",
	InvalidNewSubSlotIters:                "INVALID_NEW_SUB_SLOT_ITERS",
	InvalidCcSpVdf:                        "INVALID_CC_SP_VDF",
	InvalidRcSpVdf:                        "INVALID_RC_SP_VDF",
	InvalidCcSignature:                    "INVALID_CC_SIGNATURE",
	InvalidRcSignature:                    "INVALID_RC_SIGNATURE",
	CannotMakeCcBlock:                     "CANNOT_MAKE_CC_BLOCK",
	InvalidRcSpPrevIp:                     "INVALID_RC_SP_PREV_IP",
	InvalidRcIpPrevIp:                     "INVALID_RC_IP_PREV_IP",
	InvalidIsTransactionBlock:             "INVALID_IS_TRANSACTION_BLOCK",
	InvalidUrsbHash:                       "INVALID_URSB_HASH",
	OldPoolTarget:                         "OLD_POOL_TARGET",
	InvalidPoolSignature:                  "INVALID_POOL_SIGNATURE",
	InvalidFoliageBlockPresence:           "INVALID_FOLIAGE_BLOCK_PRESENCE",
	InvalidCcIpVdf:                        "INVALID_CC_IP_VDF",
	InvalidRcIpVdf:                        "INVALID_RC_IP_VDF",
	IpShouldBeNone:                        "IP_SHOULD_BE_NONE",
	InvalidRewardBlockHash:                "INVALID_REWARD_BLOCK_HASH",
	InvalidMadeNonOverflowInfusions:       "INVALID_MADE_NON_OVERFLOW_INFUSIONS",
	NoOverflowsInFirstSubSlotNewEpoch:     "NO_OVERFLOWS_IN_FIRST_SUB_SLOT_NEW_EPOCH",
	MempoolNotInitialized:                 "MEMPOOL_NOT_INITIALIZED",
	ShouldNotHaveIcc:                      "SHOULD_NOT_HAVE_ICC",
	ShouldHaveIcc:                         "SHOULD_HAVE_ICC",
	InvalidIccVdf:                         "INVALID_ICC_VDF",
	InvalidIccHashCc:                      "INVALID_ICC_HASH_CC",
	InvalidIccHashRc:                      "INVALID_ICC_HASH_RC",
	InvalidIccEosVdf:                      "INVALID_ICC_EOS_VDF",
	InvalidSpIndex:                        "INVALID_SP_INDEX",
	TooManyBlocks:                         "TOO_MANY_BLOCKS",
	InvalidCcChallenge:                    "INVALID_CC_CHALLENGE",
	InvalidPrefarm:                        "INVALID_PREFARM",
	AssertSecondsRelativeFailed:           "ASSERT_SECONDS_RELATIVE_FAILED",
	BadCoinbaseSignature:                  "BAD_COINBASE_SIGNATURE",
	NoTransactionsWhileSyncing:            "NO_TRANSACTIONS_WHILE_SYNCING",
	AlreadyIncludingTransaction:           "ALREADY_INCLUDING_TRANSACTION",
	IncompatibleNetworkId:                 "INCOMPATIBLE_NETWORK_ID",
	PreSoftForkMaxGeneratorSize:           "PRE_SOFT_FORK_MAX_GENERATOR_SIZE",
	InvalidRequiredIters:                  "INVALID_REQUIRED_ITERS",
	TooManyGeneratorRefs:                  "TOO_MANY_GENERATOR_REFS",
	AssertMyParentIdFailed:                "ASSERT_MY_PARENT_ID_FAILED",
	AssertMyPuzzlehashFailed:              "ASSERT_MY_PUZZLEHASH_FAILED",
	AssertMyAmountFailed:                  "ASSERT_MY_AMOUNT_FAILED",
	GeneratorRuntimeError:                 "GENERATOR_RUNTIME_ERROR",
	InvalidCostResult:                     "INVALID_COST_RESULT",
	InvalidTransactionsGeneratorRefsRoot:  "INVALID_TRANSACTIONS_GENERATOR_REFS_ROOT",
	FutureGeneratorRefs:                   "FUTURE_GENERATOR_REFS",
	GeneratorRefHasNoGenerator:            "GENERATOR_REF_HAS_NO_GENERATOR",
	DoubleSpendInFork:                     "DOUBLE_SPEND_IN_FORK",
	InvalidFeeTooCloseToZero:              "INVALID_FEE_TOO_CLOSE_TO_ZERO",
	CoinAmountNegative:                    "COIN_AMOUNT_NEGATIVE",
	InternalProtocolError:                 "INTERNAL_PROTOCOL_ERROR",
	InvalidSpendBundle:                    "INVALID_SPEND_BUNDLE",
	FailedGettingGeneratorMultiprocessing: "FAILED_GETTING_GENERATOR_MULTIPROCESSING",
	AssertBeforeSecondsAbsoluteFailed:     "ASSERT_BEFORE_SECONDS_ABSOLUTE_FAILED",
	AssertBeforeSecondsRelativeFailed:     "ASSERT_BEFORE_SECONDS_RELATIVE_FAILED",
	AssertBeforeHeightAbsoluteFailed:      "ASSERT_BEFORE_HEIGHT_ABSOLUTE_FAILED",
	AssertBeforeHeightRelativeFailed:      "ASSERT_BEFORE_HEIGHT_RELATIVE_FAILED",
	AssertConcurrentSpendFailed:           "ASSERT_CONCURRENT_SPEND_FAILED",
	AssertConcurrentPuzzleFailed:          "ASSERT_CONCURRENT_PUZZLE_FAILED",
	ImpossibleSecondsRelativeConstraints:  "IMPOSSIBLE_SECONDS_RELATIVE_CONSTRAINTS",
	ImpossibleSecondsAbsoluteConstraints:  "IMPOSSIBLE_SECONDS_ABSOLUTE_CONSTRAINTS",
	ImpossibleHeightRelativeConstraints:   "IMPOSSIBLE_HEIGHT_RELATIVE_CONSTRAINTS",
	ImpossibleHeightAbsoluteConstraints:   "IMPOSSIBLE_HEIGHT_ABSOLUTE_CONSTRAINTS",
	AssertMyBirthSecondsFailed:            "ASSERT_MY_BIRTH_SECONDS_FAILED",
	AssertMyBirthHeightFailed:             "ASSERT_MY_BIRTH_HEIGHT_FAILED",
	AssertEphemeralFailed:                 "ASSERT_EPHEMERAL_FAILED",
	EphemeralRelativeCondition:            "EPHEMERAL_RELATIVE_CONDITION",
	InvalidSoftforkCondition:              "INVALID_SOFTFORK_CONDITION",
	InvalidSoftforkCost:                   "INVALID_SOFTFORK_COST",
	TooManyAnnouncements:                  "TOO_MANY_ANNOUNCEMENTS",
	InvalidMessageMode:                    "INVALID_MESSAGE_MODE",
	InvalidCoinId:                         "INVALID_COIN_ID",
	MessageNotSentOrReceived:              "MESSAGE_NOT_SENT_OR_RECEIVED",
	InvalidTransactionsGeneratorEncoding:  "INVALID_TRANSACTIONS_GENERATOR_ENCODING",
	TooManySpends:                         "TOO_MANY_SPENDS",
	InvalidHeaderMmrRoot:                  "INVALID_HEADER_MMR_ROOT",
	InvalidBlockVersion:                   "INVALID_BLOCK_VERSION",
	Timeout:                               "TIMEOUT",
	ComplexGeneratorReceived:              "COMPLEX_GENERATOR_RECEIVED",
	AssumevalidBlockMismatch:              "ASSUMEVALID_BLOCK_MISMATCH",
}
