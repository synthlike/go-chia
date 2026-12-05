"""Generates go-chia's test vectors with chia-blockchain.

Usage: python gen_vectors.py CHIA_BLOCKCHAIN_CHECKOUT GO_CHIA_REPO

It needs a Python environment with chia-blockchain's dependencies
(chia_rs, clvm, ...). The vectors were generated with chia-blockchain
ee31a4c (2026-12-03) and chia_rs 0.55.
"""

import json
import os
import random
import sys

sys.path.insert(0, sys.argv[1])
REPO = sys.argv[2]

from chia.types.blockchain_format.program import Program  # noqa: E402
from chia_rs import Coin  # noqa: E402
from chia_rs.sized_bytes import bytes32  # noqa: E402
from chia_rs.sized_ints import uint64  # noqa: E402

rng = random.Random(7)


def b32() -> bytes32:
    return bytes32(bytes(rng.getrandbits(8) for _ in range(32)))


def sp(p: Program) -> object:
    """p as the SerializedProgram coin spends hold."""
    from chia.types.blockchain_format.serialized_program import SerializedProgram

    return SerializedProgram.from_bytes(bytes(p))


def write(rel: str, data: object) -> None:
    path = os.path.join(REPO, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        json.dump(data, f, indent=1)
        f.write("\n")


def chia_vectors() -> None:
    from chia.wallet.cat_wallet.cat_utils import CAT_MOD

    coins = []
    for amount in [0, 1, 127, 128, 255, 256, 1000, 2**31, 2**63, 2**64 - 1]:
        c = Coin(b32(), b32(), uint64(amount))
        coins.append({"parent": c.parent_coin_info.hex(), "puzzle_hash": c.puzzle_hash.hex(),
                      "amount": amount, "id": c.name().hex()})
    values = [0, 1, -1, 127, 128, -128, 255, 2**64, b"", b"\x00", b"hello", bytes(63), bytes(64),
              bytes(8191), bytes(8192), [1, 2, 3], [b"a", [b"b", []], (1, 2)], (b"x", b"y")]
    programs = []
    for v in values:
        p = Program.to(v)
        programs.append({"hex": bytes(p).hex(), "tree_hash": p.get_tree_hash().hex()})
    args = [Program.to(b32()), Program.to(42), Program.to([1, (2, 3)])]
    curried = CAT_MOD.curry(*args)
    curry = {"mod": bytes(CAT_MOD).hex(), "args": [bytes(a).hex() for a in args],
             "curried": bytes(curried).hex(), "tree_hash": curried.get_tree_hash().hex()}
    write("chia/testdata/vectors.json", {"coins": coins, "programs": programs, "curry": curry})


def bls_vectors() -> None:
    from chia_rs import AugSchemeMPL, G2Element

    keys = []
    sigs = []
    for i in range(4):
        sk = AugSchemeMPL.key_gen(bytes([i]) * 32)
        msg = bytes(rng.getrandbits(8) for _ in range(i * 20))
        sig = AugSchemeMPL.sign(sk, msg)
        keys.append({"sk": bytes(sk).hex(), "pk": bytes(sk.get_g1()).hex(), "msg": msg.hex(), "sig": bytes(sig).hex()})
        sigs.append(sig)
    pk_sum = keys and bytes(AugSchemeMPL.key_gen(bytes([0]) * 32).get_g1() + AugSchemeMPL.key_gen(bytes([1]) * 32).get_g1()).hex()
    write("bls/testdata/vectors.json", {
        "keys": keys,
        "aggregate": bytes(AugSchemeMPL.aggregate(sigs)).hex(),
        "pk_sum_0_1": pk_sum,
        "infinity_sig": bytes(G2Element()).hex(),
    })


def spend_bundle_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend, SpendBundle

    from chia.types.blockchain_format.serialized_program import SerializedProgram

    spends = []
    for amount in [1, 1_000_000_000_000]:
        puzzle = Program.to((1, [[51, b32(), amount], [51, b32(), 0]]))
        coin = Coin(b32(), puzzle.get_tree_hash(), uint64(amount))
        spends.append(CoinSpend(coin, SerializedProgram.from_bytes(bytes(puzzle)), SerializedProgram.from_bytes(bytes(Program.to([])))))
    sig = AugSchemeMPL.sign(AugSchemeMPL.key_gen(bytes(32)), b"msg")
    sb = SpendBundle(spends, sig)
    write("chia/testdata/spend_bundle.json", {
        "bytes": bytes(sb).hex(),
        "id": sb.name().hex(),
        "json": sb.to_json_dict(),
        "additions": [{"parent": c.parent_coin_info.hex(), "puzzle_hash": c.puzzle_hash.hex(), "amount": c.amount}
                      for c in sb.additions()],
    })


def conditions_vectors() -> None:
    from chia.types.condition_opcodes import ConditionOpcode
    from chia.util.hash import std_hash

    opcodes = {op.name: op.value[0] for op in ConditionOpcode}
    ph, coin_id = b32(), b32()
    write("conditions/testdata/vectors.json", {
        "opcodes": opcodes,
        "puzzle_hash": ph.hex(),
        "coin_id": coin_id.hex(),
        "create_coin": bytes(Program.to([51, ph, 1000])).hex(),
        "create_coin_memo": bytes(Program.to([51, ph, 2**64 - 1, [ph, b"note"]])).hex(),
        "reserve_fee": bytes(Program.to([52, 0])).hex(),
        "coin_announcement_id": std_hash(coin_id + b"hello").hex(),
        "puzzle_announcement_id": std_hash(ph + b"hello").hex(),
    })


def address_vectors() -> None:
    from chia.util.bech32m import encode_puzzle_hash

    out = []
    for prefix in ["xch", "txch"]:
        for _ in range(3):
            ph = b32()
            out.append({"puzzle_hash": ph.hex(), "prefix": prefix, "address": encode_puzzle_hash(ph, prefix)})
    write("address/testdata/vectors.json", out)


def network_vectors() -> None:
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    names = ["ME", "PARENT", "PUZZLE", "AMOUNT", "PUZZLE_AMOUNT", "PARENT_AMOUNT", "PARENT_PUZZLE"]
    write("network/testdata/mainnet.json",
          {n: getattr(C, f"AGG_SIG_{n}_ADDITIONAL_DATA").hex() for n in names})


def puzzle_vectors() -> None:
    import chia_puzzles_py.programs as p

    names = ["P2_DELEGATED_PUZZLE_OR_HIDDEN_PUZZLE", "CAT_PUZZLE", "EVERYTHING_WITH_SIGNATURE", "GENESIS_BY_COIN_ID",
             "DELEGATED_TAIL", "SINGLETON_TOP_LAYER_V1_1", "SINGLETON_LAUNCHER", "P2_SINGLETON", "SETTLEMENT_PAYMENT"]
    write("puzzles/testdata/hashes.json", {n: getattr(p, n + "_HASH").hex() for n in names})


def sign_bundle(spends, sks) -> object:
    """Signs coin spends with chia's condition tools and validates the
    bundle with chia_rs's mempool validation."""
    from chia_rs import AugSchemeMPL, SpendBundle, validate_clvm_and_signature

    from chia.consensus.condition_tools import conditions_dict_for_solution, pkm_pairs_for_conditions_dict
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    keys = {bytes(sk.get_g1()): sk for sk in sks}
    sigs = []
    for cs in spends:
        conds = conditions_dict_for_solution(cs.puzzle_reveal, cs.solution, C.MAX_BLOCK_COST_CLVM)
        for pk, msg in pkm_pairs_for_conditions_dict(conds, cs.coin, C.AGG_SIG_ME_ADDITIONAL_DATA):
            sigs.append(AugSchemeMPL.sign(keys[bytes(pk)], msg))
    sb = SpendBundle(spends, AugSchemeMPL.aggregate(sigs))
    validate_clvm_and_signature(sb, C.MAX_BLOCK_COST_CLVM, C, 0)
    return sb


def standard_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.util.bech32m import encode_puzzle_hash
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH,
        calculate_synthetic_public_key,
        calculate_synthetic_secret_key,
        puzzle_for_pk,
        solution_for_conditions,
    )

    keys = []
    sks = []
    for seed in [b"\x11", b"\x22"]:
        sk = AugSchemeMPL.key_gen(seed * 32)
        pk = sk.get_g1()
        ph = puzzle_for_pk(pk).get_tree_hash()
        synth_sk = calculate_synthetic_secret_key(sk, DEFAULT_HIDDEN_PUZZLE_HASH)
        sks.append(synth_sk)
        keys.append({
            "sk": bytes(sk).hex(), "pk": bytes(pk).hex(),
            "synthetic_pk": bytes(calculate_synthetic_public_key(pk, DEFAULT_HIDDEN_PUZZLE_HASH)).hex(),
            "synthetic_sk": bytes(synth_sk).hex(),
            "puzzle": bytes(puzzle_for_pk(pk)).hex(), "puzzle_hash": ph.hex(),
            "address": encode_puzzle_hash(ph, "xch"), "testnet_address": encode_puzzle_hash(ph, "txch"),
        })
    ph0 = bytes32.fromhex(keys[0]["puzzle_hash"])
    ph1 = bytes32.fromhex(keys[1]["puzzle_hash"])
    puzzle = puzzle_for_pk(AugSchemeMPL.key_gen(b"\x11" * 32).get_g1())
    coins = [Coin(b32(), ph0, uint64(1000)), Coin(b32(), ph0, uint64(500))]
    # the spends standard.Layer.Send makes for: pay 1200 to ph1 (hinted), fee 100, change to ph0
    primary = [[Op.CREATE_COIN, ph1, 1200, [ph1]], [Op.CREATE_COIN, ph0, 200], [Op.RESERVE_FEE, 100]]
    other = [[Op.ASSERT_CONCURRENT_SPEND, coins[0].name()]]
    spends = [CoinSpend(coins[0], sp(puzzle), sp(solution_for_conditions(primary))),
              CoinSpend(coins[1], sp(puzzle), sp(solution_for_conditions(other)))]
    sb = sign_bundle(spends, sks[:1])
    write("puzzles/standard/testdata/vectors.json", {
        "keys": keys,
        "coins": [{"parent_coin_info": "0x" + c.parent_coin_info.hex(), "puzzle_hash": "0x" + c.puzzle_hash.hex(),
                   "amount": c.amount} for c in coins],
        "bundle": bytes(sb).hex(),
    })


def sign_vectors() -> None:
    from chia.consensus.condition_tools import agg_sig_additional_data, make_aggsig_final_message
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C
    from chia.types.condition_opcodes import ConditionOpcode as Op

    coin = Coin(b32(), b32(), uint64(123456))
    data = agg_sig_additional_data(C.AGG_SIG_ME_ADDITIONAL_DATA)
    msg = b"message"
    ops = [Op.AGG_SIG_PARENT, Op.AGG_SIG_PUZZLE, Op.AGG_SIG_AMOUNT, Op.AGG_SIG_PUZZLE_AMOUNT,
           Op.AGG_SIG_PARENT_AMOUNT, Op.AGG_SIG_PARENT_PUZZLE, Op.AGG_SIG_ME]
    write("sign/testdata/messages.json", {
        "coin": {"parent_coin_info": "0x" + coin.parent_coin_info.hex(), "puzzle_hash": "0x" + coin.puzzle_hash.hex(),
                 "amount": coin.amount},
        "message": msg.hex(),
        "final": {str(op.value[0]): make_aggsig_final_message(op, msg, coin, data).hex() for op in ops},
    })


def coin_json(c) -> dict:
    return {"parent_coin_info": "0x" + c.parent_coin_info.hex(), "puzzle_hash": "0x" + c.puzzle_hash.hex(),
            "amount": c.amount}


def cat_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.cat_wallet.cat_utils import CAT_MOD, SpendableCAT, construct_cat_puzzle, \
        unsigned_spend_bundle_for_spendable_cats
    from chia.wallet.lineage_proof import LineageProof
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia_puzzles_py.programs import EVERYTHING_WITH_SIGNATURE, GENESIS_BY_COIN_ID

    sk0 = AugSchemeMPL.key_gen(b"\x11" * 32)
    sk1 = AugSchemeMPL.key_gen(b"\x22" * 32)
    synth0 = calculate_synthetic_secret_key(sk0, DEFAULT_HIDDEN_PUZZLE_HASH)
    inner0 = puzzle_for_pk(sk0.get_g1())
    ph0 = inner0.get_tree_hash()
    ph1 = puzzle_for_pk(sk1.get_g1()).get_tree_hash()

    def issuance(make_tail, keys):
        # what cat.issue builds: the XCH coin pays the eve coin, fee and change
        xch = Coin(b32(), ph0, uint64(10000))
        tail = make_tail(xch)
        asset = tail.get_tree_hash()
        eve_ph = construct_cat_puzzle(CAT_MOD, asset, inner0).get_tree_hash()
        xch_conds = [[Op.CREATE_COIN, eve_ph, 1000], [Op.CREATE_COIN, ph0, 8990], [Op.RESERVE_FEE, 10]]
        eve = Coin(xch.name(), eve_ph, uint64(1000))
        inner_sol = solution_for_conditions([[Op.CREATE_COIN, ph0, 1000, [ph0]], [Op.CREATE_COIN, None, -113, tail, []]])
        cat_spends = unsigned_spend_bundle_for_spendable_cats(
            CAT_MOD, [SpendableCAT(eve, asset, inner0, inner_sol, lineage_proof=LineageProof())]).coin_spends
        spends = [CoinSpend(xch, sp(inner0), sp(solution_for_conditions(xch_conds)))] + list(cat_spends)
        sb = sign_bundle(spends, keys)
        return {"xch_coin": coin_json(xch), "asset_id": asset.hex(), "bundle": bytes(sb).hex()}

    by_coin = issuance(lambda xch: Program.from_bytes(GENESIS_BY_COIN_ID).curry(xch.name()), [synth0])
    sig_tail = Program.from_bytes(EVERYTHING_WITH_SIGNATURE).curry(sk1.get_g1())
    with_sig = issuance(lambda xch: sig_tail, [synth0, sk1])
    with_sig["tail_pk"] = bytes(sk1.get_g1()).hex()

    # a transfer of two CAT coins whose parents were CATs
    asset = sig_tail.get_tree_hash()
    cat_ph0 = construct_cat_puzzle(CAT_MOD, asset, inner0).get_tree_hash()
    parents = [Coin(b32(), cat_ph0, uint64(600)), Coin(b32(), cat_ph0, uint64(400))]
    coins = [Coin(p.name(), cat_ph0, p.amount) for p in parents]
    primary = solution_for_conditions([[Op.CREATE_COIN, ph1, 700, [ph1]], [Op.CREATE_COIN, ph0, 300, [ph0]]])
    cats = [SpendableCAT(c, asset, inner0, primary if i == 0 else solution_for_conditions([]),
                         lineage_proof=LineageProof(p.parent_coin_info, ph0, uint64(p.amount)))
            for i, (c, p) in enumerate(zip(coins, parents))]
    transfer = sign_bundle(list(unsigned_spend_bundle_for_spendable_cats(CAT_MOD, cats).coin_spends), [synth0])
    write("puzzles/cat/testdata/vectors.json", {
        "genesis_by_coin_id": by_coin,
        "everything_with_signature": with_sig,
        "transfer": {"asset_id": asset.hex(), "parents": [coin_json(p) for p in parents],
                     "coins": [coin_json(c) for c in coins], "bundle": bytes(transfer).hex()},
    })


def singleton_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st

    sk0 = AugSchemeMPL.key_gen(b"\x11" * 32)
    sk1 = AugSchemeMPL.key_gen(b"\x22" * 32)
    synth0 = calculate_synthetic_secret_key(sk0, DEFAULT_HIDDEN_PUZZLE_HASH)
    synth1 = calculate_synthetic_secret_key(sk1, DEFAULT_HIDDEN_PUZZLE_HASH)
    inner0, inner1 = puzzle_for_pk(sk0.get_g1()), puzzle_for_pk(sk1.get_g1())
    ph0, ph1 = inner0.get_tree_hash(), inner1.get_tree_hash()

    # launch: the XCH coin creates the launcher, change and fee, in the
    # order standard.Layer.Send writes them, then asserts the announcement
    xch = Coin(b32(), ph0, uint64(10000))
    (create_launcher, assert_ann), launcher_spend = st.launch_conditions_and_coinsol(xch, inner0, [], uint64(1))
    xch_conds = [create_launcher, [Op.CREATE_COIN, ph0, 9989], [Op.RESERVE_FEE, 10], assert_ann]
    launch = sign_bundle([CoinSpend(xch, sp(inner0), sp(solution_for_conditions(xch_conds))), launcher_spend], [synth0])
    launcher_id = launcher_spend.coin.name()

    # the eve coin goes to key 1
    eve = Coin(launcher_id, st.puzzle_hash_for_singleton(launcher_id, ph0), uint64(1))
    eve_sol = st.solution_for_singleton(st.lineage_proof_for_coinsol(launcher_spend), uint64(1),
                                        solution_for_conditions([[Op.CREATE_COIN, ph1, 1, [ph1]]]))
    eve_spend = CoinSpend(eve, sp(st.puzzle_for_singleton(launcher_id, inner0)), sp(eve_sol))
    transfer = sign_bundle([eve_spend], [synth0])

    # key 1 claims a p2_singleton coin and sends it to key 0
    child = Coin(eve.name(), st.puzzle_hash_for_singleton(launcher_id, ph1), uint64(1))
    p2 = Coin(b32(), st.pay_to_singleton_puzzle(launcher_id).get_tree_hash(), uint64(5000))
    assertion, announcement, claim_spend = st.claim_p2_singleton(p2, ph1, launcher_id)
    child_conds = [[Op.CREATE_COIN, ph1, 1, [ph1]], [Op.CREATE_COIN, ph0, 5000], announcement, assertion]
    child_sol = st.solution_for_singleton(st.lineage_proof_for_coinsol(eve_spend), uint64(1),
                                          solution_for_conditions(child_conds))
    child_spend = CoinSpend(child, sp(st.puzzle_for_singleton(launcher_id, inner1)), sp(child_sol))
    claim = sign_bundle([child_spend, claim_spend], [synth1])
    write("puzzles/singleton/testdata/vectors.json", {
        "xch_coin": coin_json(xch), "launcher_id": launcher_id.hex(), "launch": bytes(launch).hex(),
        "transfer": bytes(transfer).hex(), "p2_coin": coin_json(p2), "claim": bytes(claim).hex(),
        "p2_puzzle_hash": p2.puzzle_hash.hex(),
    })


chia_vectors()
bls_vectors()
spend_bundle_vectors()
conditions_vectors()
address_vectors()
network_vectors()
puzzle_vectors()
standard_vectors()
sign_vectors()
cat_vectors()
singleton_vectors()
